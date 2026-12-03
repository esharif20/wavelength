package radar

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/skills"
)

type countPub struct{ n atomic.Int64 }

func (p *countPub) Publish(context.Context, []byte) error { p.n.Add(1); return nil }

func cpuSeconds() float64 {
	var r syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &r)
	tv := func(t syscall.Timeval) float64 { return float64(t.Sec) + float64(t.Usec)/1e6 }
	return tv(r.Utime) + tv(r.Stime)
}

// TestLiveTickCPU measures one real tick over the seeded boards (network).
// Run with LIVE_TICK=1.
func TestLiveTickCPU(t *testing.T) {
	if os.Getenv("LIVE_TICK") != "1" {
		t.Skip("set LIVE_TICK=1 to hit the real ATS boards")
	}
	raw, err := os.ReadFile("../../../../seed/tech-companies.json")
	if err != nil {
		t.Fatal(err)
	}
	var seed struct {
		Companies []struct {
			Name string `json:"name"`
			ATS  struct {
				Type string `json:"type"`
				Slug string `json:"slug"`
			} `json:"ats"`
		} `json:"companies"`
	}
	if err := json.Unmarshal(raw, &seed); err != nil {
		t.Fatal(err)
	}
	var rows []CompanyRow
	for _, c := range seed.Companies {
		id := strings.ToLower(strings.ReplaceAll(c.Name, " ", "-"))
		rows = append(rows, CompanyRow{ID: id, Name: c.Name, ATSType: c.ATS.Type, ATSSlug: c.ATS.Slug})
	}
	tax, err := skills.Load("../../../../radars/skills/tech.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	clock := func() time.Time { return now }
	st := &memStore{companies: rows, states: map[string]SourceState{
		"workable:feed": {PolledAt: now},
		"hn_hiring":     {PolledAt: now},
	}}
	pub := &countPub{}
	tk := &Ticker{Store: st, Getter: fetch.New("wavelength-livetick-test"), Now: clock,
		Pipeline: &pipeline.Pipeline{Pub: pub, Store: pipeline.NewMemStore(), Skills: tax, Now: clock}}

	t.Logf("companies=%d", len(rows))
	t.Logf("%-5s %8s %8s %6s %6s %6s %6s %9s %9s", "tick", "cpu_s", "wall_s", "due", "polled", "304", "errs", "published", "heapMB")
	for i, adv := range []time.Duration{0, 61 * time.Minute} {
		now = now.Add(adv)
		var m0 runtime.MemStats
		runtime.ReadMemStats(&m0)
		before := pub.n.Load()
		c0, w0 := cpuSeconds(), time.Now()
		res, err := tk.Tick(context.Background())
		cpu, wall := cpuSeconds()-c0, time.Since(w0).Seconds()
		if err != nil {
			t.Fatal(err)
		}
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%-5d %8.2f %8.1f %6d %6d %6d %6d %9d %9.1f", i+1, cpu, wall, res.Due, res.Polled, res.NotModified,
			len(res.Errors), pub.n.Load()-before, float64(m.HeapAlloc)/1e6)
		t.Logf("  sys=%.1fMB", float64(m.Sys)/1e6)
		for j, e := range res.Errors {
			if j < 10 {
				t.Logf("  err: %s", e)
			}
		}
	}
}
