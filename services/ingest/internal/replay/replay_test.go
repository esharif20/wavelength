package replay

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"
)

type fakePub struct {
	mu   sync.Mutex
	msgs []Event
	at   []time.Time
}

func (f *fakePub) Publish(_ context.Context, data []byte) error {
	var e Event
	if err := json.Unmarshal(data, &e); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.msgs = append(f.msgs, e)
	f.at = append(f.at, time.Now())
	return nil
}

func load(t *testing.T) []Event {
	t.Helper()
	ev, err := Load("testdata/events.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if len(ev) != 20 {
		t.Fatalf("fixture has %d events, want 20", len(ev))
	}
	return ev
}

func TestEventIDIsStable(t *testing.T) {
	// sha256("arxiv:2611.00000")[:16], computed independently with Python hashlib.
	if got := EventID("arxiv", "2611.00000"); got != "39fee3286c981da2" {
		t.Fatalf("EventID = %q", got)
	}
	if EventID("hn", "1") == EventID("hn", "2") {
		t.Fatal("distinct source ids collide")
	}
}

func TestLoadRecomputesIDs(t *testing.T) {
	for _, e := range load(t) {
		if e.EventID != EventID(e.Source, e.SourceID) || e.ContentHash != ContentHash(e.Title, e.Text) {
			t.Fatalf("event %+v has unstable ids", e)
		}
	}
}

func TestReplayDedupesByContentHashPerRun(t *testing.T) {
	pub := &fakePub{}
	run := &RunInfo{RunID: "r1", Mode: "sharded"}
	res, err := Replay(context.Background(), load(t), pub, Config{RatePerS: 10000, Count: 100, Run: run}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture's last line repeats the first line's title and text.
	if res.Published != 19 || res.Skipped != 1 {
		t.Fatalf("result %+v, want 19 published, 1 skipped", res)
	}
	for _, m := range pub.msgs {
		if m.Run == nil || m.Run.RunID != "r1" {
			t.Fatalf("run not set on %s", m.EventID)
		}
		if _, err := time.Parse(time.RFC3339Nano, m.Trace.PublishedAt); err != nil {
			t.Fatalf("trace.published_at: %v", err)
		}
	}
	// A second run publishes the same items again: dedupe is per run.
	res2, _ := Replay(context.Background(), load(t), pub, Config{RatePerS: 10000, Count: 100}, time.Now)
	if res2.Published != 19 {
		t.Fatalf("second run published %d", res2.Published)
	}
	if pub.msgs[19].Run != nil {
		t.Fatal("normal traffic must have run = null")
	}
}

func TestReplayRespectsCountAndRate(t *testing.T) {
	pub := &fakePub{}
	start := time.Now()
	res, err := Replay(context.Background(), load(t), pub, Config{RatePerS: 50, Count: 6}, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Published != 6 {
		t.Fatalf("published %d, want 6", res.Published)
	}
	// 6 events at 50/s means 5 gaps of 20 ms.
	if el := time.Since(start); el < 90*time.Millisecond {
		t.Fatalf("6 events at 50/s took %v, want >= 100ms", el)
	}
}

func TestReplayStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	pub := &fakePub{}
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	res, err := Replay(ctx, load(t), pub, Config{RatePerS: 10, Count: 20}, time.Now)
	if err == nil || res.Published >= 20 {
		t.Fatalf("expected cancel, got %+v %v", res, err)
	}
}

func TestReplayRejectsBadConfig(t *testing.T) {
	if _, err := Replay(context.Background(), nil, &fakePub{}, Config{RatePerS: 0, Count: 1}, time.Now); err == nil {
		t.Fatal("want error")
	}
}
