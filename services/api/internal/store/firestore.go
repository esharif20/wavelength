package store

import (
	"context"
	"errors"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/api/iterator"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Firestore is the production Store. The client honours FIRESTORE_EMULATOR_HOST.
type Firestore struct{ C *firestore.Client }

func mapErr(err error) error {
	switch status.Code(err) {
	case codes.NotFound:
		return ErrNotFound
	case codes.AlreadyExists:
		return ErrExists
	}
	return err
}

func get[T any](ctx context.Context, ref *firestore.DocumentRef) (T, error) {
	var v T
	snap, err := ref.Get(ctx)
	if err != nil {
		return v, mapErr(err)
	}
	err = snap.DataTo(&v)
	return v, err
}

func all[T any](it *firestore.DocumentIterator, setID func(*T, string)) ([]T, error) {
	defer it.Stop()
	out := []T{}
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		var v T
		if err := snap.DataTo(&v); err != nil {
			return nil, err
		}
		setID(&v, snap.Ref.ID)
		out = append(out, v)
	}
}

func (f Firestore) GetUser(ctx context.Context, uid string) (User, error) {
	return get[User](ctx, f.C.Collection("users").Doc(uid))
}

func (f Firestore) PutUser(ctx context.Context, uid string, u User) error {
	_, err := f.C.Collection("users").Doc(uid).Set(ctx, u)
	return err
}

func (f Firestore) CreateSubscription(ctx context.Context, s Subscription) error {
	_, err := f.C.Collection("subscriptions").Doc(s.ID).Create(ctx, s)
	return mapErr(err)
}

func (f Firestore) GetSubscription(ctx context.Context, id string) (Subscription, error) {
	s, err := get[Subscription](ctx, f.C.Collection("subscriptions").Doc(id))
	s.ID = id
	return s, err
}

func (f Firestore) ListSubscriptions(ctx context.Context, owner string) ([]Subscription, error) {
	it := f.C.Collection("subscriptions").Where("owner_uid", "==", owner).Documents(ctx)
	return all(it, func(s *Subscription, id string) { s.ID = id })
}

func (f Firestore) ListSubscriptionsByKind(ctx context.Context, kind string) ([]Subscription, error) {
	it := f.C.Collection("subscriptions").Where("kind", "==", kind).Documents(ctx)
	return all(it, func(s *Subscription, id string) { s.ID = id })
}

func (f Firestore) UpdateSubscription(ctx context.Context, s Subscription) error {
	// Update, not Set: it fails on a missing document, so a PATCH racing a
	// DELETE cannot resurrect the subscription.
	_, err := f.C.Collection("subscriptions").Doc(s.ID).Update(ctx, subUpdates(s))
	return mapErr(err)
}

// subUpdates is every mutable stored field of s
// (TestUpdateSubscriptionWritesEveryMutableField).
func subUpdates(s Subscription) []firestore.Update {
	return []firestore.Update{
		{Path: "text", Value: s.Text},
		{Path: "weights", Value: s.Weights},
		{Path: "threshold", Value: s.Threshold},
		{Path: "pick_k", Value: s.PickK},
		{Path: "bar_n", Value: s.BarN},
		{Path: "bar_at", Value: s.BarAt},
		{Path: "base_vector_uri", Value: s.BaseVectorURI},
		{Path: "index_version", Value: s.IndexVersion},
		{Path: "updated_at", Value: s.UpdatedAt},
		{Path: "rules", Value: s.Rules},
		{Path: "stretch", Value: s.Stretch},
		{Path: "spokes", Value: s.Spokes},
		{Path: "expires_at", Value: s.ExpiresAt},
		{Path: "last_seen_at", Value: s.LastSeenAt},
	}
}

func (f Firestore) DeleteSubscription(ctx context.Context, id string) error {
	_, err := f.C.Collection("subscriptions").Doc(id).Delete(ctx)
	return mapErr(err)
}

func (f Firestore) CreateDelivery(ctx context.Context, d Delivery) error {
	_, err := f.C.Collection("deliveries").Doc(d.ID).Create(ctx, d)
	return mapErr(err)
}

func (f Firestore) RefreshDelivery(ctx context.Context, d Delivery) error {
	_, err := f.C.Collection("deliveries").Doc(d.ID).Update(ctx, []firestore.Update{
		{Path: "score", Value: d.Score}, {Path: "threshold", Value: d.Threshold},
		{Path: "contributions", Value: d.Contributions}, {Path: "below_bar", Value: d.BelowBar},
		{Path: "index_version", Value: d.IndexVersion}, {Path: "route", Value: d.Route},
		{Path: "hops", Value: d.Hops}, {Path: "event", Value: d.Event},
	})
	return mapErr(err)
}

func (f Firestore) GetDelivery(ctx context.Context, id string) (Delivery, error) {
	d, err := get[Delivery](ctx, f.C.Collection("deliveries").Doc(id))
	d.ID = id
	d.normalize()
	return d, err
}

// ListDeliveries needs the composite index deliveries(sub_id ASC, hops.delivered DESC).
func (f Firestore) ListDeliveries(ctx context.Context, subID string, limit int) ([]Delivery, error) {
	it := f.C.Collection("deliveries").Where("sub_id", "==", subID).
		OrderBy("hops.delivered", firestore.Desc).Limit(limit).Documents(ctx)
	return all(it, func(d *Delivery, id string) { d.ID = id; d.normalize() })
}

func (f Firestore) SetFeedback(ctx context.Context, id string, v int) error {
	_, err := f.C.Collection("deliveries").Doc(id).Update(ctx, []firestore.Update{{Path: "feedback", Value: v}})
	return mapErr(err)
}

func (f Firestore) SetRequirementFit(ctx context.Context, id string, fit []RequirementFit) error {
	_, err := f.C.Collection("deliveries").Doc(id).Update(ctx, []firestore.Update{{Path: "requirement_fit", Value: fit}})
	return mapErr(err)
}

func (f Firestore) DeleteDeliveries(ctx context.Context, subID, owner string) (int, error) {
	n := 0
	bw := f.C.BulkWriter(ctx)
	q := f.C.Collection("deliveries").Where("sub_id", "==", subID)
	if owner != "" {
		q = q.Where("owner_uid", "==", owner)
	}
	it := q.Select().Documents(ctx)
	defer it.Stop()
	var jobs []*firestore.BulkWriterJob
	for {
		snap, err := it.Next()
		if errors.Is(err, iterator.Done) {
			break
		}
		if err != nil {
			bw.End()
			return n, err
		}
		j, err := bw.Delete(snap.Ref)
		if err != nil {
			bw.End()
			return n, err
		}
		jobs = append(jobs, j)
	}
	bw.End()
	for _, j := range jobs {
		if _, err := j.Results(); err != nil && status.Code(err) != codes.NotFound {
			return n, err
		}
		n++
	}
	return n, nil
}

// PutEvent merges the api's archive fields into events/{id}. ingest owns
// the same document for job Events (lifecycle, content_hash, published_at
// as a string); a plain Set would wipe its fields and make every job
// republish as opened. So the api merges, keeps its own time in
// archive_published_at, and writes content_hash only when it has one, so
// it can never blank the hash ingest compares for lifecycle. MergeAll only
// accepts map data, hence the map.
func (f Firestore) PutEvent(ctx context.Context, e Event) error {
	doc := map[string]any{
		"source": e.Source, "source_id": e.SourceID, "url": e.URL, "title": e.Title, "summary": e.Summary,
		"archive_published_at": e.PublishedAt, "embed_model": e.EmbedModel,
		"vector_uri": e.VectorURI, "expires_at": e.ExpiresAt,
	}
	if e.ContentHash != "" {
		doc["content_hash"] = e.ContentHash
	}
	if e.Kind != "" {
		doc["kind"] = e.Kind
	}
	if e.Hops != (Hops{}) {
		doc["hops"] = map[string]any{"published": e.Hops.Published, "embedded": e.Hops.Embedded, "routed": e.Hops.Routed, "matched": e.Hops.Matched}
	}
	_, err := f.C.Collection("events").Doc(e.ID).Set(ctx, doc, firestore.MergeAll)
	return err
}

// EventHops reads the hops field of each events/{id} in one batch.
func (f Firestore) EventHops(ctx context.Context, ids []string) (map[string]Hops, error) {
	out := map[string]Hops{}
	if len(ids) == 0 {
		return out, nil
	}
	refs := make([]*firestore.DocumentRef, len(ids))
	for i, id := range ids {
		refs[i] = f.C.Collection("events").Doc(id)
	}
	snaps, err := f.C.GetAll(ctx, refs)
	if err != nil {
		return nil, err
	}
	for _, s := range snaps {
		if !s.Exists() {
			continue
		}
		v, err := s.DataAt("hops")
		if err != nil {
			continue
		}
		m, _ := v.(map[string]any)
		str := func(k string) string { x, _ := m[k].(string); return x }
		if h := (Hops{Published: str("published"), Embedded: str("embedded"), Routed: str("routed"), Matched: str("matched")}); h != (Hops{}) {
			out[s.Ref.ID] = h
		}
	}
	return out, nil
}

func (f Firestore) ListEvents(ctx context.Context, since time.Time) ([]Event, error) {
	it := f.C.Collection("events").Where("archive_published_at", ">=", since).Documents(ctx)
	return all(it, func(e *Event, id string) { e.ID = id })
}

func (f Firestore) CreateRun(ctx context.Context, r Run) error {
	_, err := f.C.Collection("runs").Doc(r.ID).Create(ctx, r)
	return mapErr(err)
}

func (f Firestore) GetRun(ctx context.Context, id string) (Run, error) {
	r, err := get[Run](ctx, f.C.Collection("runs").Doc(id))
	r.ID = id
	return r, err
}

func (f Firestore) ListRuns(ctx context.Context, limit int) ([]Run, error) {
	it := f.C.Collection("runs").OrderBy("started_at", firestore.Desc).Limit(limit).Documents(ctx)
	return all(it, func(r *Run, id string) { r.ID = id })
}

func (f Firestore) PutRun(ctx context.Context, r Run) error {
	_, err := f.C.Collection("runs").Doc(r.ID).Set(ctx, r)
	return err
}
