package search

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

type countingStore struct {
	store.Store
	profiles int
}

func (c *countingStore) GetProfile(ctx context.Context, uid string) (store.Profile, error) {
	c.profiles++
	return c.Store.GetProfile(ctx, uid)
}

// One GET /inbox loaded the profile view three times (verdicts, live
// scores, dots): 2 Firestore and 2 GCS reads each, 200-600 ms per load
// (lag.md R1). Within one request's view cache it loads once; outside one
// every call reads afresh (a save must be seen at once).
func TestViewLoadsOncePerRequest(t *testing.T) {
	e := testutil.New()
	if _, err := e.Core.UploadCV(context.Background(), "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	cs := &countingStore{Store: e.Store}
	p := &Profiles{Store: cs, Blob: e.Blob, Concepts: testutil.Concepts()}
	ctx := WithViewCache(context.Background())
	for range 3 {
		if _, err := p.Load(ctx, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	if cs.profiles != 1 {
		t.Fatalf("%d profile reads in one request", cs.profiles)
	}
	for range 2 {
		p.Load(context.Background(), "alice")
	}
	if cs.profiles != 3 {
		t.Fatalf("%d profile reads, want 3", cs.profiles)
	}
}
