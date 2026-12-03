package store

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/firestore"

	"github.com/esharif20/wavelength/services/ingest/internal/signals"
)

// Runs against the Firestore emulator: FIRESTORE_EMULATOR_HOST=localhost:8080.
func emulator(t *testing.T) *firestore.Client {
	t.Helper()
	if os.Getenv("FIRESTORE_EMULATOR_HOST") == "" {
		t.Skip("set FIRESTORE_EMULATOR_HOST")
	}
	c, err := firestore.NewClient(context.Background(), fmt.Sprintf("store-test-%d", time.Now().UnixNano()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestNewWatchIsSeenNextCall(t *testing.T) {
	ctx := context.Background()
	c := emulator(t)
	put := func(id string, v map[string]any) {
		if _, err := c.Collection("companies").Doc(id).Set(ctx, v, firestore.MergeAll); err != nil {
			t.Fatal(err)
		}
	}
	put("monzo", map[string]any{"name": "Monzo", "ats": map[string]any{"type": "greenhouse", "slug": "monzo"}, "tags": []string{"tech"}})
	put("acme", map[string]any{"name": "Acme", "ats": map[string]any{"type": "ashby", "slug": "acme"}, "website": "acme.dev"})
	f := &Firestore{C: c, CompaniesTTL: time.Hour}
	rows, err := f.PollableCompanies(ctx)
	if err != nil || len(rows) != 1 || rows[0].ID != "monzo" {
		t.Fatalf("%+v %v", rows, err)
	}
	if ws, err := f.Watched(ctx); err != nil || len(ws) != 0 {
		t.Fatalf("watched %+v %v", ws, err)
	}
	// A watch lands inside the cache's hour: the next call polls it.
	put("acme", map[string]any{"watched_by": []string{"alice"}, "watched_at": firestore.ServerTimestamp,
		"github_org": "acme-dev"})
	rows, err = f.PollableCompanies(ctx)
	if err != nil || len(rows) != 2 || rows[0].ID != "acme" {
		t.Fatalf("after watch %+v %v", rows, err)
	}
	ws, err := f.Watched(ctx)
	if err != nil || len(ws) != 1 || ws[0].GitHubOrg != "acme-dev" || ws[0].Website != "acme.dev" {
		t.Fatalf("watched %+v %v", ws, err)
	}
}

func TestWindowsUpdateIsAtomic(t *testing.T) {
	ctx := context.Background()
	w := Windows{C: emulator(t)}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	add := func(id, typ string) []signals.Entry {
		var fire []signals.Entry
		err := w.Update(ctx, "acme", func(st signals.State) (signals.State, error) {
			next, _, f := signals.Join(st, signals.Entry{EventID: id, Type: typ, Source: "x", At: now}, now)
			fire = f
			return next, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return fire
	}
	if f := add("a", signals.Funding); f != nil {
		t.Fatal("fired on one signal")
	}
	if f := add("b", signals.Launch); len(f) != 2 {
		t.Fatalf("fired %v", f)
	}
	snap, err := w.C.Collection("company_signals").Doc("acme").Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var st signals.State
	if err := snap.DataTo(&st); err != nil || len(st.Entries) != 2 || !st.LastHiringSoon.Equal(now) {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestTickLeaseOneHolder(t *testing.T) {
	ctx := context.Background()
	l := TickLease{C: emulator(t)}
	if ok, err := l.Acquire(ctx, "a", time.Minute); err != nil || !ok {
		t.Fatalf("a: %v %v", ok, err)
	}
	if ok, _ := l.Acquire(ctx, "b", time.Minute); ok {
		t.Fatal("b took a live lease")
	}
	if err := l.Release(ctx, "b"); err != nil {
		t.Fatal(err)
	}
	if ok, _ := l.Acquire(ctx, "b", time.Minute); ok {
		t.Fatal("b's release freed a's lease")
	}
	if err := l.Release(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if ok, err := l.Acquire(ctx, "b", time.Millisecond); err != nil || !ok {
		t.Fatalf("b after release: %v %v", ok, err)
	}
	time.Sleep(5 * time.Millisecond)
	if ok, err := l.Acquire(ctx, "c", time.Minute); err != nil || !ok {
		t.Fatalf("lapsed lease not taken: %v %v", ok, err)
	}
}

// Profile's watch upsert creates companies outside the seed with no ATS
// fields; the board poller skips them and the signal sources get them.
func TestWatchedCompanyWithoutBoard(t *testing.T) {
	ctx := context.Background()
	c := emulator(t)
	if _, err := c.Collection("companies").Doc("acme-ltd").Set(ctx, map[string]any{
		"name": "Acme Ltd", "watched_by": []string{"alice"}, "watched_at": firestore.ServerTimestamp}); err != nil {
		t.Fatal(err)
	}
	f := &Firestore{C: c, CompaniesTTL: time.Hour}
	rows, err := f.PollableCompanies(ctx)
	if err != nil || len(rows) != 0 {
		t.Fatalf("polled a company with no board: %+v %v", rows, err)
	}
	ws, err := f.Watched(ctx)
	if err != nil || len(ws) != 1 || ws[0].Company.Name != "Acme Ltd" || ws[0].Website != "" || ws[0].GitHubOrg != "" {
		t.Fatalf("watched %+v %v", ws, err)
	}
}
