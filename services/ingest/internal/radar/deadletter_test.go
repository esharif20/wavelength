package radar

import (
	"context"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
)

type memRaw struct{ got map[string]int }

func (m *memRaw) PutRaw(_ context.Context, id string, _ time.Time, ps []jobs.Posting) (string, error) {
	m.got[id] = len(ps)
	return "mem://" + id, nil
}

// A failing source goes to the DLQ each poll, opens its breaker after
// BreakerFails and is then skipped; sources that published keep their raw
// postings.
func TestTickDeadLettersRawAndBreaker(t *testing.T) {
	tk, st, _, now := setup(t)
	st.companies = append(st.companies, CompanyRow{ID: "broken", Name: "Broken", ATSType: "greenhouse", ATSSlug: "broken"})
	var dead []DeadLetter
	tk.DLQ = func(_ context.Context, d DeadLetter) error { dead = append(dead, d); return nil }
	raw := &memRaw{got: map[string]int{}}
	tk.Raw = raw
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(dead) != 1 || dead[0].SourceID != "greenhouse:broken" || dead[0].Fails != 1 {
		t.Fatalf("dead letters %+v", dead)
	}
	if raw.got["greenhouse:gocardless"] == 0 || raw.got["greenhouse:broken"] != 0 {
		t.Fatalf("raw %v", raw.got)
	}
	for i := 2; i <= BreakerFails; i++ {
		*now = now.Add(2 * time.Hour)
		if _, err := tk.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if s := st.states["greenhouse:broken"]; s.Breaker != "open" || len(dead) != BreakerFails {
		t.Fatalf("after %d failures: breaker %q, %d dead letters", BreakerFails, s.Breaker, len(dead))
	}
	// After the cool-off one trial poll runs (half open); it fails, so the
	// breaker opens for twice the interval.
	*now = now.Add(time.Hour)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(dead) != BreakerFails+1 {
		t.Fatalf("trial poll not run: %d dead letters", len(dead))
	}
	// Due by interval (1 h) but still cooling (2 h): not polled.
	*now = now.Add(time.Hour + time.Minute)
	if _, err := tk.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(dead) != BreakerFails+1 {
		t.Fatal("polled a source with an open breaker")
	}
}

func TestRepollAndBackfill(t *testing.T) {
	tk, st, pub, _ := setup(t)
	p, err := tk.Repoll(context.Background(), "greenhouse:gocardless")
	if err != nil || p.Published != 2 || st.states["greenhouse:gocardless"].PolledAt.IsZero() {
		t.Fatalf("repoll %+v %v", p, err)
	}
	if p, err := tk.Repoll(context.Background(), "greenhouse:nobody"); err != nil || p.Outcome != "not_polled" {
		t.Fatalf("unknown source %+v %v", p, err)
	}
	pub.msgs = nil
	ps := []jobs.Posting{{Source: "greenhouse", SourceID: "77", Scope: "greenhouse:gocardless",
		ATS: &jobs.ATS{Type: "greenhouse", Slug: "gocardless", JobID: "77"}, Company: jobs.Company{ID: "gocardless", Name: "GoCardless"},
		Title: "Data Analyst", HTML: "<p>SQL</p>", PublishedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}}
	if n, err := tk.Backfill(context.Background(), "greenhouse:gocardless", ps); err != nil || n != 1 {
		t.Fatalf("backfill %d %v", n, err)
	}
	if n, _ := tk.Backfill(context.Background(), "greenhouse:gocardless", ps); n != 0 {
		t.Fatal("backfill of an unchanged job published again")
	}
	for _, e := range pub.msgs {
		if e.Lifecycle == "closed" {
			t.Fatal("backfill closed a job")
		}
	}
}
