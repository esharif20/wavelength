package radar

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/discover"
	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
	"github.com/esharif20/wavelength/services/ingest/internal/pipeline"
	"github.com/esharif20/wavelength/services/ingest/internal/sources"
)

// TestLiveDiscover probes the real public boards for LIVE_DISCOVER (a
// company name) and polls the board found once, as POST /discover/names
// does, with nothing stored or published outside this process. Network;
// read-only. Prints the board, its roles and each event's level and field.
func TestLiveDiscover(t *testing.T) {
	name := os.Getenv("LIVE_DISCOVER")
	if name == "" {
		t.Skip("set LIVE_DISCOVER=<company name>")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g := fetch.New("wavelength-job-radar/1.0")
	t0 := time.Now()
	f, ok, err := discover.Prober{Get: g}.Probe(ctx, name)
	if err != nil || !ok {
		t.Fatalf("probe %q: found=%v err=%v", name, ok, err)
	}
	t.Logf("found %s:%s named %q, %d roles listed, probe %d ms", f.Type, f.Slug, f.Name, f.Roles, time.Since(t0).Milliseconds())
	pub := &memPub{}
	st := &memStore{states: map[string]SourceState{}}
	tk := &Ticker{Store: st, Getter: g, Pipeline: &pipeline.Pipeline{Pub: pub, Store: pipeline.NewMemStore(), Now: time.Now}, Now: time.Now}
	t1 := time.Now()
	p, err := tk.PollOne(ctx, CompanyRow{ID: sources.Slug(f.Name), Name: f.Name, ATSType: f.Type, ATSSlug: f.Slug, Fast: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("polled: %d roles, %d published, outcome %s, %d ms", p.Roles, p.Published, p.Outcome, time.Since(t1).Milliseconds())
	for _, e := range pub.msgs {
		b, _ := json.Marshal(map[string]any{"title": e.Title, "seniority": e.Seniority, "role_type": e.RoleType, "field": e.Field, "remote": e.Remote, "city": e.Location.City, "country": e.Location.Country})
		t.Log(string(b))
	}
}
