package core_test

import (
	"context"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

func TestOneGmailAddressBelongsToOneProfile(t *testing.T) {
	e := testutil.New()
	ctx := context.Background()
	for _, uid := range []string{"alice", "bob"} {
		if err := e.Store.PutProfile(ctx, store.Profile{UID: uid}); err != nil {
			t.Fatal(err)
		}
	}
	a, tok, err := e.Core.AddEmailAccount(ctx, "alice", "Personal", "Alice@Gmail.com")
	if err != nil || tok != "" || a.Address != "alice@gmail.com" || a.TokenHash != "" {
		t.Fatalf("keyless add: %+v %q %v", a, tok, err)
	}
	if _, _, err := e.Core.AddEmailAccount(ctx, "bob", "Mine", "alice@gmail.com"); err == nil {
		t.Fatal("bob connected alice's address")
	}
	p, _ := e.Store.GetProfile(ctx, "alice")
	if len(p.EmailIngestAddresses) != 1 || len(p.EmailIngestTokenHashes) != 0 {
		t.Fatalf("mirrors: %v %v", p.EmailIngestAddresses, p.EmailIngestTokenHashes)
	}
	// A Bearer with no verifier configured is refused, not trusted.
	if _, _, err := e.Core.EmailIngestCaller(ctx, "Bearer x.y.z", ""); err == nil {
		t.Fatal("bearer accepted without a verifier")
	}
	// A keyless account has no token, so an empty token header finds nothing.
	if _, _, err := e.Core.EmailIngestCaller(ctx, "", ""); err == nil {
		t.Fatal("empty token accepted")
	}
}
