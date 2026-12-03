package emailingest

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// JR-34 review #1: 14k distinct job anchors in one block (854 KB, under the
// 1 MB cap) took 10 s of CPU. Parse must stay near-linear.
func TestParseManyAnchorsIsFast(t *testing.T) {
	var b strings.Builder
	b.WriteString("<html><body><div>")
	for i := 0; i < 14000; i++ {
		fmt.Fprintf(&b, `<a href="https://www.linkedin.com/jobs/view/41%08d">x</a>`, i)
	}
	b.WriteString("</div></body></html>")
	if b.Len() > MaxBody {
		t.Fatalf("fixture %d bytes over the cap", b.Len())
	}
	start := time.Now()
	_, err := Parse(strings.NewReader(b.String()))
	took := time.Since(start)
	if err != ErrFormat {
		t.Fatalf("err %v", err)
	}
	// Measured ~10 s before the fix; the bound is loose for -race.
	if took > 1500*time.Millisecond {
		t.Fatalf("Parse took %s on 14k anchors", took)
	}
}

// Many distinct ids are not all tried: only the first MaxAttempts are.
func TestParseTriesAtMostMaxAttemptsIds(t *testing.T) {
	var b strings.Builder
	b.WriteString("<html><body>")
	for i := 0; i < MaxAttempts; i++ {
		fmt.Fprintf(&b, `<div><a href="https://www.linkedin.com/jobs/view/42%08d">promoted</a></div>`, i)
	}
	b.WriteString(`<div><a href="https://www.linkedin.com/jobs/view/4300000001">Data Engineer</a><p>Acme · London</p></div>`)
	b.WriteString("</body></html>")
	if _, err := Parse(strings.NewReader(b.String())); err != ErrFormat {
		t.Fatalf("card after %d tried ids was read: %v", MaxAttempts, err)
	}
}

// JR-34 review #3: bidi overrides, isolates and other invisible format
// characters are dropped from what reaches Firestore, the UI and ICS.
func TestCleanDropsBidiAndInvisibles(t *testing.T) {
	in := "Eng\u202eexe.gnp\u202c \u2066x\u2069 so\u00adft \u200e\u200f\u200b\ufeff\u2060done \u202a\u202b\u202d"
	got := clean(in)
	if got != "Engexe.gnp x soft done" {
		t.Fatalf("clean = %q", got)
	}
	for _, r := range got {
		if r >= 0x2000 || r == 0xad {
			t.Fatalf("kept %U in %q", r, got)
		}
	}
	html := `<div><a href="https://www.linkedin.com/jobs/view/4300000002">Data` + "\u202e" + ` Engineer</a><p>Ac` + "\u2067" + `me · Lon` + "\u00ad" + `don</p></div>`
	jobs, err := Parse(strings.NewReader(html))
	if err != nil || jobs[0].Title != "Data Engineer" || jobs[0].Company != "Acme" || jobs[0].Location != "London" {
		t.Fatalf("%+v %v", jobs, err)
	}
}

type recIndex struct {
	index
	seen []Seen
}

func (r *recIndex) Remember(_ context.Context, s Seen) error {
	r.seen = append(r.seen, s)
	return nil
}

// JR-34 review #4: an alert's Event is recorded with ingest's dedupe fields
// (simhash, simhash_bands, canonical_key, source), so a board posting of the
// same job that arrives later finds it and collapses into its event_id.
func TestIngestRecordsDedupeFields(t *testing.T) {
	p := &pub{}
	idx := &recIndex{}
	s := &Service{Index: idx, Events: p, Now: func() time.Time { return time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC) }}
	res, err := s.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html")))
	if err != nil || len(res.Published) != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	if len(idx.seen) != 2 {
		t.Fatalf("recorded %d", len(idx.seen))
	}
	r := idx.seen[0]
	if r.EventID != res.Published[0] || r.SimHash != "87e7e3ff92020758" || r.CanonicalKey != "simhash:87e7e3ff92020758" ||
		strings.Join(r.Bands, ",") != strings.Join(Bands(0x87e7e3ff92020758), ",") || r.Title != "Graduate Software Engineer" ||
		r.Company.Name != "Northwind Ltd" || r.SourceID != "4100000001" {
		t.Fatalf("%+v", r)
	}
	// A failed publish records nothing, so no board posting collapses into an Event that never went out.
	idx2 := &recIndex{}
	s2 := &Service{Index: idx2, Events: failPub{}, Now: time.Now}
	if _, err := s2.Ingest(context.Background(), sender, bytes.NewReader(fixture(t, "alert_table.html"))); err == nil || len(idx2.seen) != 0 {
		t.Fatalf("err %v, recorded %d", err, len(idx2.seen))
	}
}

type failPub struct{}

func (failPub) Publish(context.Context, []byte) error { return fmt.Errorf("pubsub down") }
