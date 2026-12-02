// Package replay publishes Events from the frozen snapshot to events.raw at a
// controlled rate, for demos and Lab runs.
package replay

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"
)

// Event is the envelope in schemas/event.json. The replayer never sets vector
// or embed_model; the embedder does.
type Event struct {
	EventID     string   `json:"event_id"`
	Source      string   `json:"source"`
	SourceID    string   `json:"source_id"`
	URL         string   `json:"url"`
	Title       string   `json:"title"`
	Text        string   `json:"text"`
	PublishedAt string   `json:"published_at"`
	ContentHash string   `json:"content_hash"`
	Run         *RunInfo `json:"run"`
	Trace       Trace    `json:"trace"`
}

// RunInfo marks an Event as part of a Lab run; nil for normal traffic.
type RunInfo struct {
	RunID string `json:"run_id"`
	Mode  string `json:"mode"`
	K     int    `json:"k,omitempty"`
}

type Trace struct {
	PublishedAt string `json:"published_at,omitempty"`
}

// EventID is the stable id: the first 16 hex chars of sha256(source:source_id),
// so replaying the same item twice gives the same id and deliveries dedupe.
func EventID(source, sourceID string) string {
	h := sha256.Sum256([]byte(source + ":" + sourceID))
	return hex.EncodeToString(h[:])[:16]
}

// ContentHash is sha256 hex of title + "\n" + text, per schemas/event.json.
func ContentHash(title, text string) string {
	h := sha256.Sum256([]byte(title + "\n" + text))
	return hex.EncodeToString(h[:])
}

// Load reads a JSON-lines snapshot. Ids and content hashes are recomputed so a
// snapshot with stale values cannot break dedupe.
func Load(path string) ([]Event, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for line := 1; sc.Scan(); line++ {
		if len(sc.Bytes()) == 0 {
			continue
		}
		var e Event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s:%d: %w", path, line, err)
		}
		e.EventID = EventID(e.Source, e.SourceID)
		e.ContentHash = ContentHash(e.Title, e.Text)
		e.Run, e.Trace = nil, Trace{}
		out = append(out, e)
	}
	return out, sc.Err()
}

// Publisher sends one message to events.raw and returns once it is accepted.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

type Config struct {
	RatePerS float64
	Count    int
	Run      *RunInfo
}

type Result struct {
	Published int `json:"published"`
	Skipped   int `json:"skipped_duplicates"`
}

// Replay publishes up to cfg.Count Events from events in order, at most
// cfg.RatePerS per second. Events whose content_hash was already published in
// this call are skipped, so a run can publish fewer than Count when the
// snapshot has fewer distinct items.
func Replay(ctx context.Context, events []Event, pub Publisher, cfg Config, now func() time.Time) (Result, error) {
	if cfg.RatePerS <= 0 || cfg.Count <= 0 {
		return Result{}, errors.New("rate_per_s and count must be positive")
	}
	interval := time.Duration(float64(time.Second) / cfg.RatePerS)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	seen := make(map[string]bool, cfg.Count)
	var res Result
	for i := range events {
		if res.Published >= cfg.Count {
			break
		}
		e := events[i]
		if seen[e.ContentHash] {
			res.Skipped++
			continue
		}
		seen[e.ContentHash] = true
		if res.Published > 0 {
			select {
			case <-ctx.Done():
				return res, ctx.Err()
			case <-tick.C:
			}
		}
		e.Run = cfg.Run
		e.Trace = Trace{PublishedAt: now().UTC().Format(time.RFC3339Nano)}
		data, err := json.Marshal(e)
		if err != nil {
			return res, err
		}
		if err := pub.Publish(ctx, data); err != nil {
			return res, fmt.Errorf("publish %s: %w", e.EventID, err)
		}
		res.Published++
	}
	return res, nil
}
