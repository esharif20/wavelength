package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func (f Firestore) GetProfile(ctx context.Context, uid string) (Profile, error) {
	p, err := get[Profile](ctx, f.C.Collection("profiles").Doc(uid))
	p.UID = uid
	return p, err
}

func (f Firestore) ProfileByCalendarToken(ctx context.Context, hash string) (Profile, error) {
	return f.profileBy(ctx, "calendar_token_hash", hash)
}

func (f Firestore) ProfileByEmailIngestToken(ctx context.Context, hash string) (Profile, error) {
	p, err := f.profileByMember(ctx, "email_ingest_token_hashes", hash)
	if errors.Is(err, ErrNotFound) && hash != "" {
		// A JR-34 token not yet folded into an account.
		return f.profileBy(ctx, "email_ingest_token_hash", hash)
	}
	return p, err
}

func (f Firestore) ProfilesByEmailAddress(ctx context.Context, address string) ([]Profile, error) {
	if address == "" {
		return nil, nil
	}
	docs, err := f.C.Collection("profiles").Where("email_ingest_addresses", "array-contains", address).Limit(2).Documents(ctx).GetAll()
	if err != nil {
		return nil, claimErr(err)
	}
	out := make([]Profile, 0, len(docs))
	for _, d := range docs {
		var p Profile
		if err := d.DataTo(&p); err != nil {
			return nil, err
		}
		p.UID = d.Ref.ID
		out = append(out, p)
	}
	return out, nil
}

// claimErr maps a claim's error to the store's sentinels or to its gRPC
// code alone: Firestore's text names the document, whose id is the address.
func claimErr(err error) error {
	switch err := mapErr(err); {
	case err == nil, errors.Is(err, ErrExists), errors.Is(err, ErrNotFound):
		return err
	default:
		return fmt.Errorf("store: email address claim: %s", status.Code(err))
	}
}

func (f Firestore) ClaimEmailAddress(ctx context.Context, address, uid string, at time.Time) error {
	ref := f.C.Collection("email_addresses").Doc(address)
	return claimErr(f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if err == nil {
			var a EmailClaim
			if err := snap.DataTo(&a); err != nil {
				return err
			}
			if a.UID != uid {
				return ErrExists
			}
			return nil
		}
		if status.Code(err) != codes.NotFound {
			return err
		}
		return tx.Create(ref, EmailClaim{UID: uid, At: at})
	}))
}

func (f Firestore) ReleaseEmailAddress(ctx context.Context, address, uid string) error {
	ref := f.C.Collection("email_addresses").Doc(address)
	return claimErr(f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		snap, err := tx.Get(ref)
		if status.Code(err) == codes.NotFound {
			return nil
		}
		if err != nil {
			return err
		}
		var a EmailClaim
		if err := snap.DataTo(&a); err != nil || a.UID != uid {
			return err
		}
		return tx.Delete(ref)
	}))
}

func (f Firestore) EmailAddressOwner(ctx context.Context, address string) (string, error) {
	a, err := f.EmailAddressClaim(ctx, address)
	return a.UID, err
}

func (f Firestore) EmailAddressClaim(ctx context.Context, address string) (EmailClaim, error) {
	a, err := get[EmailClaim](ctx, f.C.Collection("email_addresses").Doc(address))
	return a, claimErr(err)
}

func (f Firestore) ProfilesWithEmailAccounts(ctx context.Context) ([]Profile, error) {
	docs, err := f.C.Collection("profiles").Where("email_ingest_on", "==", true).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Profile, 0, len(docs))
	for _, d := range docs {
		var p Profile
		if err := d.DataTo(&p); err != nil {
			return nil, err
		}
		p.UID = d.Ref.ID
		out = append(out, p)
	}
	return out, nil
}

// profileByMember is the one profile whose array field holds v.
func (f Firestore) profileByMember(ctx context.Context, field, v string) (Profile, error) {
	if v == "" {
		return Profile{}, ErrNotFound
	}
	docs, err := f.C.Collection("profiles").Where(field, "array-contains", v).Limit(1).Documents(ctx).GetAll()
	if err != nil {
		return Profile{}, err
	}
	if len(docs) == 1 {
		var p Profile
		if err := docs[0].DataTo(&p); err != nil {
			return Profile{}, err
		}
		p.UID = docs[0].Ref.ID
		return p, nil
	}
	return Profile{}, ErrNotFound
}

func (f Firestore) AlertOwners(ctx context.Context) ([]Profile, error) {
	legacy, err := f.C.Collection("profiles").Where("email_ingest_token_hash", ">", "").Limit(10).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	accounts, err := f.C.Collection("profiles").Where("email_ingest_on", "==", true).Limit(10).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Profile, 0, len(legacy)+len(accounts))
	seen := map[string]bool{}
	for _, d := range append(legacy, accounts...) {
		if seen[d.Ref.ID] {
			continue
		}
		seen[d.Ref.ID] = true
		var p Profile
		if err := d.DataTo(&p); err != nil {
			return nil, err
		}
		p.UID = d.Ref.ID
		out = append(out, p)
	}
	return out, nil
}

// profileBy finds the one profile whose token-hash field is hash.
func (f Firestore) profileBy(ctx context.Context, field, hash string) (Profile, error) {
	if hash == "" {
		return Profile{}, ErrNotFound
	}
	docs, err := f.C.Collection("profiles").Where(field, "==", hash).Limit(1).Documents(ctx).GetAll()
	if err != nil {
		return Profile{}, err
	}
	if len(docs) == 0 {
		return Profile{}, ErrNotFound
	}
	var p Profile
	if err := docs[0].DataTo(&p); err != nil {
		return Profile{}, err
	}
	p.UID = docs[0].Ref.ID
	return p, nil
}

func (f Firestore) PutProfile(ctx context.Context, p Profile) error {
	_, err := f.C.Collection("profiles").Doc(p.UID).Set(ctx, p)
	return err
}

func (f Firestore) DeleteProfile(ctx context.Context, uid string) error {
	_, err := f.C.Collection("profiles").Doc(uid).Delete(ctx)
	return mapErr(err)
}

func (f Firestore) ListInactiveProfiles(ctx context.Context, before time.Time) ([]string, error) {
	it := f.C.Collection("profiles").Where("last_active_at", "<", before).Select().Documents(ctx)
	defer it.Stop()
	var out []string
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		out = append(out, snap.Ref.ID)
	}
}

func (f Firestore) GetApplication(ctx context.Context, id string) (Application, error) {
	a, err := get[Application](ctx, f.C.Collection("applications").Doc(id))
	a.ID = id
	return a, err
}

func (f Firestore) PutApplication(ctx context.Context, a Application) error {
	_, err := f.C.Collection("applications").Doc(a.ID).Set(ctx, a)
	return err
}

// byUID selects {uid}__* documents by id range, so it needs no uid field
// and no composite index.
func (f Firestore) byUID(coll, uid string) firestore.Query {
	c := f.C.Collection(coll)
	return c.OrderBy(firestore.DocumentID, firestore.Asc).
		StartAt(c.Doc(uid + "__")).EndBefore(c.Doc(uid + "_`"))
}

func (f Firestore) ListApplications(ctx context.Context, uid string) ([]Application, error) {
	return all(f.byUID("applications", uid).Documents(ctx), func(a *Application, id string) { a.ID = id })
}

func (f Firestore) deleteAll(ctx context.Context, q firestore.Query) error {
	it := q.Select().Documents(ctx)
	defer it.Stop()
	bw := f.C.BulkWriter(ctx)
	var jobs []*firestore.BulkWriterJob
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			bw.End()
			return err
		}
		j, err := bw.Delete(snap.Ref)
		if err != nil {
			bw.End()
			return err
		}
		jobs = append(jobs, j)
	}
	bw.End()
	for _, j := range jobs {
		if _, err := j.Results(); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
			return err
		}
	}
	return nil
}

func (f Firestore) DeleteApplications(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.byUID("applications", uid))
}

func (f Firestore) CreateTailoring(ctx context.Context, t Tailoring) error {
	_, err := f.C.Collection("tailorings").Doc(t.ID).Create(ctx, t)
	return mapErr(err)
}

func (f Firestore) GetTailoring(ctx context.Context, id string) (Tailoring, error) {
	t, err := get[Tailoring](ctx, f.C.Collection("tailorings").Doc(id))
	t.ID = id
	return t, err
}

func (f Firestore) ClaimTailoringHeal(ctx context.Context, id string, at time.Time) (bool, error) {
	ref := f.C.Collection("tailorings").Doc(id)
	won := false
	err := f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		won = false
		snap, err := tx.Get(ref)
		if status.Code(err) == codes.NotFound {
			return nil
		}
		if err != nil {
			return err
		}
		if v, err := snap.DataAt("heal_attempted_at"); err == nil && v != nil {
			return nil
		}
		won = true
		return tx.Update(ref, []firestore.Update{{Path: "heal_attempted_at", Value: at}})
	})
	return won, mapErr(err)
}

func (f Firestore) SetCover(ctx context.Context, uid, eventID string, note CoverNote) error {
	_, err := f.C.Collection("tailorings").Doc(UserDocID(uid, eventID)).Set(ctx,
		map[string]any{"uid": uid, "event_id": eventID, "cover": note},
		firestore.Merge([]string{"uid"}, []string{"event_id"}, []string{"cover"}))
	return mapErr(err)
}

func (f Firestore) DeleteTailorings(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.byUID("tailorings", uid))
}

// ListDeliveriesSince uses the deliveries(sub_id ASC, hops.delivered DESC) index.
func (f Firestore) ListDeliveriesSince(ctx context.Context, subID, since string) ([]Delivery, error) {
	it := f.C.Collection("deliveries").Where("sub_id", "==", subID).Where("hops.delivered", ">=", since).
		OrderBy("hops.delivered", firestore.Desc).Documents(ctx)
	return all(it, func(d *Delivery, id string) { d.ID = id; d.normalize() })
}

func (f Firestore) CloseEvent(ctx context.Context, eventID string, at time.Time) error {
	for _, coll := range []string{"deliveries", "applications"} {
		snaps, err := f.C.Collection(coll).Where("event_id", "==", eventID).Documents(ctx).GetAll()
		if err != nil {
			return err
		}
		for _, s := range snaps {
			if v, err := s.DataAt("closed_at"); err == nil && v != nil {
				continue // keep the first close time on a redelivered message
			}
			if _, err := s.Ref.Update(ctx, []firestore.Update{{Path: "closed_at", Value: at}}); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
				return err
			}
		}
	}
	return nil
}

func (f Firestore) ReopenEvent(ctx context.Context, eventID string) error {
	for _, coll := range []string{"deliveries", "applications"} {
		snaps, err := f.C.Collection(coll).Where("event_id", "==", eventID).Documents(ctx).GetAll()
		if err != nil {
			return err
		}
		for _, s := range snaps {
			if v, err := s.DataAt("closed_at"); err != nil || v == nil {
				continue
			}
			if _, err := s.Ref.Update(ctx, []firestore.Update{{Path: "closed_at", Value: firestore.Delete}}); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
				return err
			}
		}
	}
	return nil
}

func (f Firestore) RefreshEvent(ctx context.Context, eventID, publishedAt, company string) error {
	snaps, err := f.C.Collection("deliveries").Where("event_id", "==", eventID).Documents(ctx).GetAll()
	if err != nil {
		return err
	}
	for _, s := range snaps {
		ups := []firestore.Update{{Path: "event.published_at", Value: publishedAt}}
		if company != "" {
			ups = append(ups, firestore.Update{Path: "event.company", Value: company})
		}
		if _, err := s.Ref.Update(ctx, ups); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
			return err
		}
	}
	return nil
}

// TouchProfile is an Update, not a Set: it fails on a missing document, so
// a GET racing a DELETE cannot bring the profile (and its CV bullets) back.
func (f Firestore) TouchProfile(ctx context.Context, uid string, at time.Time) error {
	_, err := f.C.Collection("profiles").Doc(uid).Update(ctx, []firestore.Update{{Path: "last_active_at", Value: at}})
	return mapErr(err)
}

// RegisterBoard sets ats (and name, and watched_at so ingest sweeps it on
// the next tick) in a transaction, so a seeded company's own board and
// name are never replaced.
func (f Firestore) RegisterBoard(ctx context.Context, companyID, name, atsType, slug string) error {
	ref := f.C.Collection("companies").Doc(companyID)
	return mapErr(f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		doc, err := tx.Get(ref)
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		fields := map[string]any{}
		if doc == nil || !doc.Exists() {
			fields["name"] = name
		} else {
			if n, _ := doc.Data()["name"].(string); n == "" {
				fields["name"] = name
			}
			if a, ok := doc.Data()["ats"].(map[string]any); ok && a["slug"] != nil && a["slug"] != "" {
				return nil
			}
		}
		fields["ats"] = map[string]any{"type": atsType, "slug": slug}
		fields["watched_at"] = firestore.ServerTimestamp
		return tx.Set(ref, fields, firestore.MergeAll)
	}))
}

// WatchCompany edits only watched_by (ArrayUnion/ArrayRemove), so it never
// races ingest's writes to the rest of the company doc; Update fails on a
// missing company rather than creating a stub.
func (f Firestore) WatchCompany(ctx context.Context, companyID, name, uid string, on bool) error {
	ref := f.C.Collection("companies").Doc(companyID)
	ups := []firestore.Update{{Path: "watched_by", Value: firestore.ArrayRemove(uid)}}
	if on {
		// watched_at in the same write: ingest polls a company's board on
		// the next tick after it changes (JR-29b).
		ups = []firestore.Update{{Path: "watched_by", Value: firestore.ArrayUnion(uid)},
			{Path: "watched_at", Value: firestore.ServerTimestamp}}
	}
	// Update first, so a seeded company keeps its own name and fields.
	_, err := ref.Update(ctx, ups)
	err = mapErr(err)
	switch {
	case !errors.Is(err, ErrNotFound):
		return err
	case !on:
		return nil // nothing to unwatch
	case name == "":
		return ErrNotFound
	}
	// Not seeded (a Workable or HN company): create it. MergeAll, so a
	// concurrent watch or seed write is merged, not replaced.
	_, err = ref.Set(ctx, map[string]any{"name": name, "watched_by": firestore.ArrayUnion(uid),
		"watched_at": firestore.ServerTimestamp}, firestore.MergeAll)
	return mapErr(err)
}

func (f Firestore) CompanyOnOwnersJob(ctx context.Context, uid, subID, companyID string) (string, error) {
	qs := []firestore.Query{f.C.Collection("applications").Where("uid", "==", uid).Where("event.company_id", "==", companyID)}
	if subID != "" {
		qs = append(qs, f.C.Collection("deliveries").Where("sub_id", "==", subID).Where("event.company_id", "==", companyID))
	}
	for _, q := range qs {
		docs, err := q.Select("event.company").Limit(1).Documents(ctx).GetAll()
		if err != nil {
			return "", err
		}
		if len(docs) > 0 {
			name, _ := docs[0].DataAt("event.company")
			s, _ := name.(string)
			return s, nil
		}
	}
	return "", ErrNotFound
}

func (f Firestore) UnwatchAll(ctx context.Context, uid string) error {
	it := f.C.Collection("companies").Where("watched_by", "array-contains", uid).Documents(ctx)
	defer it.Stop()
	for {
		d, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return nil
		}
		if err != nil {
			return err
		}
		if _, err := d.Ref.Update(ctx, []firestore.Update{{Path: "watched_by", Value: firestore.ArrayRemove(uid)}}); err != nil && !errors.Is(mapErr(err), ErrNotFound) {
			return err
		}
	}
}

func (f Firestore) WatchedCompanies(ctx context.Context, uid string) ([]string, error) {
	docs, err := f.C.Collection("companies").Where("watched_by", "array-contains", uid).Select().Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(docs))
	for _, d := range docs {
		out = append(out, d.Ref.ID)
	}
	sort.Strings(out)
	return out, nil
}

func (f Firestore) devices(uid string) *firestore.CollectionRef {
	return f.C.Collection("profiles").Doc(uid).Collection("devices")
}

func (f Firestore) PutDevice(ctx context.Context, uid, token string, at time.Time) error {
	_, err := f.devices(uid).Doc(DeviceID(token)).Set(ctx, map[string]any{"token": token, "created_at": at})
	return err
}

func (f Firestore) ListDevices(ctx context.Context, uid string) ([]string, error) {
	docs, err := f.devices(uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, d := range docs {
		if t, ok := d.Data()["token"].(string); ok && t != "" {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (f Firestore) DeleteDevice(ctx context.Context, uid, token string) error {
	_, err := f.devices(uid).Doc(DeviceID(token)).Delete(ctx)
	return mapErr(err)
}

// DeleteDevices is needed because deleting profiles/{uid} leaves its
// subcollections in place.
func (f Firestore) DeleteDevices(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.devices(uid).Query)
}

// CreatePushMarker reads the profile in the same transaction: DELETE
// /profile writes status deleting before it removes the markers, so a
// marker either commits before that write (and the cascade removes it) or
// sees it and is refused.
func (f Firestore) CreatePushMarker(ctx context.Context, uid, key string, at time.Time) error {
	prof := f.C.Collection("profiles").Doc(uid)
	ref := f.C.Collection("push_sent").Doc(uid + "__" + key)
	err := f.C.RunTransaction(ctx, func(ctx context.Context, tx *firestore.Transaction) error {
		s, err := tx.Get(prof)
		if status.Code(err) == codes.NotFound {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if st, _ := s.Data()["status"].(string); st == ProfileDeleting {
			return ErrNotFound
		}
		if _, err := tx.Get(ref); err == nil {
			return ErrExists
		} else if status.Code(err) != codes.NotFound {
			return err
		}
		return tx.Create(ref, map[string]any{"at": at})
	})
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrExists) {
		return err
	}
	return mapErr(err)
}

func (f Firestore) DeletePushMarkers(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.byUID("push_sent", uid))
}

// ListApplicationsInState uses the automatic single-field index on state.
func (f Firestore) ListApplicationsInState(ctx context.Context, state string) ([]Application, error) {
	it := f.C.Collection("applications").Where("state", "==", state).Documents(ctx)
	return all(it, func(a *Application, id string) { a.ID = id })
}
