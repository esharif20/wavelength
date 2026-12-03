package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/firestore"
)

func emulator(t *testing.T) (context.Context, Firestore) {
	t.Helper()
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("FIRESTORE_EMULATOR_HOST not set")
	}
	ctx := context.Background()
	c, err := firestore.NewClient(ctx, fmt.Sprintf("wavelength-test-%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return ctx, Firestore{C: c}
}

// ingest writes job fields on events/{id}; archiving the same Event from
// the api must leave them intact and readable by ingest.
func TestFirestoreEmulatorPutEventKeepsIngestFields(t *testing.T) {
	ctx, f := emulator(t)
	ref := f.C.Collection("events").Doc("job1")
	if _, err := ref.Set(ctx, map[string]any{"kind": "job", "lifecycle": "opened", "content_hash": "h1",
		"published_at": "2026-12-01T09:00:00Z", "title": "SRE"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if err := f.PutEvent(ctx, Event{ID: "job1", Source: "greenhouse", Title: "SRE", PublishedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	snap, err := ref.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := snap.Data()
	if d["lifecycle"] != "opened" || d["kind"] != "job" || d["content_hash"] != "h1" || d["published_at"] != "2026-12-01T09:00:00Z" {
		t.Fatalf("ingest fields changed: %v", d)
	}
	// ingest decodes published_at into a string field.
	var ing struct {
		PublishedAt string `firestore:"published_at"`
	}
	if err := snap.DataTo(&ing); err != nil {
		t.Fatalf("ingest can no longer read the doc: %v", err)
	}
	evs, err := f.ListEvents(ctx, now.Add(-time.Minute))
	if err != nil || len(evs) != 1 || evs[0].ID != "job1" || !evs[0].PublishedAt.Equal(now) {
		t.Fatalf("ListEvents %+v %v", evs, err)
	}
}

func TestFirestoreEmulatorProfileCascadeQueries(t *testing.T) {
	ctx, f := emulator(t)
	old := time.Now().Add(-100 * 24 * time.Hour).UTC()
	for _, uid := range []string{"alice", "alice_x", "bob"} {
		if err := f.PutProfile(ctx, Profile{UID: uid, Seniority: "grad", LastActiveAt: old}); err != nil {
			t.Fatal(err)
		}
		for _, ev := range []string{"e1", "e2"} {
			if err := f.PutApplication(ctx, Application{ID: UserDocID(uid, ev), UID: uid, EventID: ev, State: "new"}); err != nil {
				t.Fatal(err)
			}
			if err := f.CreateTailoring(ctx, Tailoring{ID: UserDocID(uid, ev), UID: uid, EventID: ev, Status: "ready"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := f.CreateTailoring(ctx, Tailoring{ID: UserDocID("alice", "e1")}); err != ErrExists {
		t.Fatalf("second create: %v", err)
	}
	apps, err := f.ListApplications(ctx, "alice")
	if err != nil || len(apps) != 2 {
		t.Fatalf("alice apps %d %v", len(apps), err)
	}
	// The {uid}__ id range must not reach "alice_x__...".
	if err := f.DeleteApplications(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if err := f.DeleteTailorings(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	for uid, want := range map[string]int{"alice": 0, "alice_x": 2, "bob": 2} {
		apps, _ := f.ListApplications(ctx, uid)
		if len(apps) != want {
			t.Errorf("%s: %d applications, want %d", uid, len(apps), want)
		}
		_, err := f.GetTailoring(ctx, UserDocID(uid, "e1"))
		if (err == nil) != (want > 0) {
			t.Errorf("%s tailoring: %v", uid, err)
		}
	}
	uids, err := f.ListInactiveProfiles(ctx, time.Now().Add(-90*24*time.Hour))
	if err != nil || len(uids) != 3 {
		t.Fatalf("inactive %v %v", uids, err)
	}
	if err := f.DeleteProfile(ctx, "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.GetProfile(ctx, "alice"); err != ErrNotFound {
		t.Fatalf("after delete: %v", err)
	}
	// A touch after a DELETE must not bring the profile back.
	if err := f.TouchProfile(ctx, "alice", time.Now()); err != ErrNotFound {
		t.Fatalf("touch of a deleted profile: %v", err)
	}
	if _, err := f.GetProfile(ctx, "alice"); err != ErrNotFound {
		t.Fatalf("touch re-created the profile: %v", err)
	}
	if err := f.TouchProfile(ctx, "bob", time.Now()); err != nil {
		t.Fatal(err)
	}
	if p, _ := f.GetProfile(ctx, "bob"); p.Seniority != "grad" {
		t.Fatalf("touch changed other fields: %+v", p)
	}
}

func TestFirestoreEmulatorSetCoverKeepsTailoring(t *testing.T) {
	ctx, f := emulator(t)
	id := UserDocID("alice", "e1")
	if err := f.CreateTailoring(ctx, Tailoring{ID: id, UID: "alice", EventID: "e1", Status: "ready",
		Bullets: []TailoredBullet{{BulletID: "b1", Original: "x", Ladder: []Rung{{Text: "y"}}}}}); err != nil {
		t.Fatal(err)
	}
	note := CoverNote{Text: "Hi.", Dials: CoverDials{Warmth: 0.5}, Model: "m",
		Checks:    []SentenceCheck{{Text: "Hi.", Supported: true, Unsupported: []string{}}},
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if err := f.SetCover(ctx, "alice", "e1", note); err != nil {
		t.Fatal(err)
	}
	got, err := f.GetTailoring(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "ready" || len(got.Bullets) != 1 || got.Bullets[0].BulletID != "b1" {
		t.Fatalf("tailoring fields lost: %+v", got)
	}
	if got.Cover == nil || got.Cover.Text != "Hi." || !got.Cover.CreatedAt.Equal(note.CreatedAt) {
		t.Fatalf("cover %+v", got.Cover)
	}
	// A second note replaces the first.
	note.Text = "Hello."
	if err := f.SetCover(ctx, "alice", "e1", note); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.GetTailoring(ctx, id); got.Cover.Text != "Hello." || got.Status != "ready" {
		t.Fatalf("second cover %+v", got)
	}
}

func TestFirestoreEmulatorProfileByCalendarToken(t *testing.T) {
	ctx, f := emulator(t)
	if err := f.PutProfile(ctx, Profile{UID: "cal-alice", CalendarTokenHash: "h1"}); err != nil {
		t.Fatal(err)
	}
	if p, err := f.ProfileByCalendarToken(ctx, "h1"); err != nil || p.UID != "cal-alice" {
		t.Fatalf("%+v %v", p, err)
	}
	for _, h := range []string{"h2", ""} {
		if _, err := f.ProfileByCalendarToken(ctx, h); err != ErrNotFound {
			t.Fatalf("%q: %v", h, err)
		}
	}
}

func TestFirestoreEmulatorWatchCompany(t *testing.T) {
	ctx, f := emulator(t)
	ref := f.C.Collection("companies").Doc("w-acme")
	if _, err := ref.Set(ctx, map[string]any{"name": "Acme", "tags": []string{"tech"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.WatchCompany(ctx, "w-acme", "Acme Renamed", "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := f.WatchCompany(ctx, "w-acme", "", "u2", true); err != nil {
		t.Fatal(err)
	}
	d, _ := ref.Get(ctx)
	m := d.Data()
	if w, _ := m["watched_by"].([]any); len(w) != 2 || m["watched_at"] == nil || m["name"] != "Acme" {
		t.Fatalf("after watch: %v", m)
	}
	if ids, err := f.WatchedCompanies(ctx, "u1"); err != nil || len(ids) != 1 || ids[0] != "w-acme" {
		t.Fatalf("watched: %v %v", ids, err)
	}
	if err := f.UnwatchAll(ctx, "u1"); err != nil {
		t.Fatal(err)
	}
	if err := f.WatchCompany(ctx, "w-acme", "", "u2", false); err != nil {
		t.Fatal(err)
	}
	d, _ = ref.Get(ctx)
	if w, _ := d.Data()["watched_by"].([]any); len(w) != 0 {
		t.Fatalf("after unwatch: %v", d.Data())
	}
	// An existing company keeps its own name and fields.
	if d, _ := ref.Get(ctx); d.Data()["name"] != "Acme" || d.Data()["tags"] == nil {
		t.Fatalf("seeded fields changed: %v", d.Data())
	}
	// A company ingest never seeded is created from the owner's job.
	if err := f.WatchCompany(ctx, "w-new", "NewCo", "u1", true); err != nil {
		t.Fatal(err)
	}
	if err := f.WatchCompany(ctx, "w-new", "NewCo", "u2", true); err != nil {
		t.Fatal(err)
	}
	nd, err := f.C.Collection("companies").Doc("w-new").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := nd.Data()["watched_by"].([]any); len(w) != 2 || nd.Data()["name"] != "NewCo" || nd.Data()["watched_at"] == nil {
		t.Fatalf("created: %v", nd.Data())
	}
	if err := f.WatchCompany(ctx, "w-gone", "", "u1", false); err != nil {
		t.Fatalf("unwatch with no doc: %v", err)
	}
	if err := f.WatchCompany(ctx, "w-missing", "", "u1", true); err != ErrNotFound {
		t.Fatalf("missing company: %v", err)
	}
	if _, err := f.C.Collection("companies").Doc("w-missing").Get(ctx); err == nil {
		t.Fatal("a watch created a stub company")
	}
}

func TestFirestoreEmulatorCompanyOnOwnersJob(t *testing.T) {
	ctx, f := emulator(t)
	if err := f.PutApplication(ctx, Application{ID: UserDocID("co-u1", "e1"), UID: "co-u1", EventID: "e1",
		Event: DeliveryEvent{Company: "App Co", CompanyID: "co-app"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateDelivery(ctx, Delivery{ID: DeliveryID("co-sub1", "e2"), SubID: "co-sub1", OwnerUID: "co-u1", EventID: "e2",
		Event: DeliveryEvent{Company: "Del Co", CompanyID: "co-del"}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"co-app": "App Co", "co-del": "Del Co"} {
		if name, err := f.CompanyOnOwnersJob(ctx, "co-u1", "co-sub1", id); err != nil || name != want {
			t.Fatalf("%s: %q %v", id, name, err)
		}
	}
	if _, err := f.CompanyOnOwnersJob(ctx, "co-u2", "co-sub2", "co-app"); err != ErrNotFound {
		t.Fatalf("another user's job: %v", err)
	}
}

func TestFirestoreEmulatorPushState(t *testing.T) {
	ctx, f := emulator(t)
	now := time.Now().UTC()
	if err := f.PutProfile(ctx, Profile{UID: "pu1"}); err != nil {
		t.Fatal(err)
	}
	if err := f.PutProfile(ctx, Profile{UID: "pu-del", Status: ProfileDeleting}); err != nil {
		t.Fatal(err)
	}
	for _, uid := range []string{"pu-del", "pu-none"} {
		if err := f.CreatePushMarker(ctx, uid, "closing__e1", now); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", uid, err)
		}
	}
	for _, tok := range []string{"p-tok-a", "p-tok-b"} {
		if err := f.PutDevice(ctx, "pu1", tok, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.PutDevice(ctx, "pu2", "p-tok-c", now); err != nil {
		t.Fatal(err)
	}
	if err := f.DeleteDevice(ctx, "pu1", "p-tok-a"); err != nil {
		t.Fatal(err)
	}
	if toks, err := f.ListDevices(ctx, "pu1"); err != nil || len(toks) != 1 || toks[0] != "p-tok-b" {
		t.Fatalf("devices %v %v", toks, err)
	}
	if err := f.CreatePushMarker(ctx, "pu1", "closing__e1", now); err != nil {
		t.Fatal(err)
	}
	if err := f.CreatePushMarker(ctx, "pu1", "closing__e1", now); !errors.Is(err, ErrExists) {
		t.Fatalf("second marker: %v", err)
	}
	if err := f.DeleteDevices(ctx, "pu1"); err != nil {
		t.Fatal(err)
	}
	if err := f.DeletePushMarkers(ctx, "pu1"); err != nil {
		t.Fatal(err)
	}
	if toks, _ := f.ListDevices(ctx, "pu1"); len(toks) != 0 {
		t.Fatalf("left %v", toks)
	}
	if toks, _ := f.ListDevices(ctx, "pu2"); len(toks) != 1 {
		t.Fatalf("other user's device removed: %v", toks)
	}
	for _, id := range []string{"pc-soon", "pc-late"} {
		if err := f.PutApplication(ctx, Application{ID: UserDocID("pu1", id), UID: "pu1", EventID: id, State: "push-test-ready"}); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := f.ListApplicationsInState(ctx, "push-test-ready"); err != nil || len(got) != 2 {
		t.Fatalf("in state %+v %v", got, err)
	}
}
