package pipeline

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/jobs"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

type indexMsg struct {
	topic, key string
	body       map[string]any
}

type memIndex struct{ msgs []indexMsg }

func (m *memIndex) PublishOrdered(_ context.Context, topic, key string, data []byte) error {
	var b map[string]any
	if err := json.Unmarshal(data, &b); err != nil {
		return err
	}
	m.msgs = append(m.msgs, indexMsg{topic, key, b})
	return nil
}

func (m *memIndex) take() []indexMsg { x := m.msgs; m.msgs = nil; return x }

func TestIndexPublishesOnlyContentChanges(t *testing.T) {
	pl, pub, _ := newPL()
	ix := &memIndex{}
	pl.Index = ix
	a := ghPosting("1", "Backend Engineer", "Build payments")
	run(t, pl, gh, true, a)
	got := ix.take()
	if len(got) != 1 || got[0].topic != TopicUpserted || got[0].key != "greenhouse|1" {
		t.Fatalf("open: %+v", got)
	}
	id := got[0].body["job_id"]
	if id != JobID("greenhouse", "monzo", "1") || got[0].body["board"] != "monzo" || got[0].body["content_hash"] == "" {
		t.Fatalf("upserted body %+v", got[0].body)
	}
	pub.take()
	if run(t, pl, gh, true, a); len(ix.take()) != 0 {
		t.Fatal("unchanged job sent to the index")
	}
	a2 := ghPosting("1", "Backend Engineer", "Build payments and ledgers")
	run(t, pl, gh, true, a2)
	if got := ix.take(); len(got) != 1 || got[0].body["job_id"] != id {
		t.Fatalf("edit keeps job_id: %+v", got)
	}
	run(t, pl, gh, true)
	run(t, pl, gh, true)
	got = ix.take()
	if len(got) != 1 || got[0].topic != TopicClosed || got[0].body["reason"] != CloseAbsent || got[0].body["job_id"] != id {
		t.Fatalf("close: %+v", got)
	}
}

// A job listed again after one miss starts its count over.
func TestMissResetsWhenListedAgain(t *testing.T) {
	pl, pub, st := newPL()
	a, b := ghPosting("1", "Backend Engineer", "x"), ghPosting("2", "Data Engineer", "y")
	run(t, pl, gh, true, a, b)
	pub.take()
	run(t, pl, gh, true, a)
	run(t, pl, gh, true, a, b)
	run(t, pl, gh, true, a)
	if got := pub.take(); len(got) != 0 {
		t.Fatalf("closed though never missed twice in a row: %+v", got)
	}
	for _, d := range st.Docs {
		if d.Title == "Data Engineer" && d.Missed != 1 {
			t.Fatalf("missed %d", d.Missed)
		}
	}
}

// A page that answered 404 or 410 closes its job even in an incomplete poll.
func TestGoneClosesAtOnce(t *testing.T) {
	pl, pub, _ := newPL()
	a, b := ghPosting("1", "Backend Engineer", "x"), ghPosting("2", "Data Engineer", "y")
	run(t, pl, gh, true, a, b)
	pub.take()
	if _, err := pl.Process(context.Background(), gh, sources.Result{Postings: []jobs.Posting{a}, Gone: []string{"2"}}, nil); err != nil {
		t.Fatal(err)
	}
	got := pub.take()
	if len(got) != 1 || got[0].Lifecycle != "closed" || got[0].CloseReason != CloseGone {
		t.Fatalf("%+v", got)
	}
}

// A listed job past its validThrough closes; a new one is not opened.
func TestValidThroughPassedCloses(t *testing.T) {
	pl, pub, _ := newPL()
	pl.Now = func() time.Time { return t0 }
	a := ghPosting("1", "Backend Engineer", "x")
	run(t, pl, gh, true, a)
	pub.take()
	past := t0.Add(-time.Hour)
	a.ClosesAt = &past
	run(t, pl, gh, true, a)
	got := pub.take()
	if len(got) != 1 || got[0].Lifecycle != "closed" || got[0].CloseReason != CloseValidThrough {
		t.Fatalf("%+v", got)
	}
	n := ghPosting("9", "New Role", "z")
	n.ClosesAt = &past
	if run(t, pl, gh, true, a, n); len(pub.take()) != 0 {
		t.Fatal("expired job opened")
	}
}
