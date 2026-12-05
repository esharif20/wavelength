package search

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
)

// The packer embeds only titles with no vector yet, in batches, and a
// second run with nothing new embeds nothing.
func TestWriteTitleVectorsEmbedsOnlyMissing(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	a := newArchive(e)
	for i := 0; i < titleBatch+6; i++ {
		// Two spellings of each title share one vector.
		for _, title := range []string{fmt.Sprintf("AI Engineer %d", i), fmt.Sprintf("ai engineer, %d", i)} {
			if err := a.Put(ctx, Job{EventID: fmt.Sprintf("%s-%d", title[:2], i), Title: title, Vector: testutil.RandUnit(uint64(i))}); err != nil {
				t.Fatal(err)
			}
		}
	}
	emb := &testutil.Embedder{}
	added, total, err := a.WriteTitleVectors(ctx, emb, time.Minute)
	if err != nil || added != titleBatch+6 || total != titleBatch+6 || emb.Calls != 2 {
		t.Fatalf("first run: added %d total %d calls %d err %v", added, total, emb.Calls, err)
	}
	m, err := a.ReadTitleVectors(ctx)
	if err != nil || len(m["ai engineer 3"]) == 0 {
		t.Fatalf("read %d titles, err %v", len(m), err)
	}
	if err := a.Put(ctx, Job{EventID: "new", Title: "LLM Engineer", Vector: testutil.RandUnit(99)}); err != nil {
		t.Fatal(err)
	}
	emb.Calls = 0
	added, total, err = a.WriteTitleVectors(ctx, emb, time.Minute)
	if err != nil || added != 1 || total != titleBatch+7 || emb.Calls != 1 {
		t.Fatalf("second run: added %d total %d calls %d err %v", added, total, emb.Calls, err)
	}
	// An embedder outage keeps the file as it was.
	emb.Err = fmt.Errorf("down")
	if added, total, err = a.WriteTitleVectors(ctx, emb, time.Minute); err != nil || added != 0 || total != titleBatch+7 {
		t.Fatalf("outage: added %d total %d err %v", added, total, err)
	}
}

// A title close in meaning to the role phrase is the role without a word
// of it; one below titleGate is another role.
func TestTitleGate(t *testing.T) {
	jobs := []Job{{EventID: "ai", Title: "AI Engineer"}, {EventID: "agent", Title: "Agent Builder"}, {EventID: "chef", Title: "Chef"}}
	q := testutil.RandUnit(1)
	for i := range jobs {
		jobs[i].Vector = testutil.RandUnit(uint64(10 + i))
	}
	for i := 0; i < relatedTop; i++ {
		jobs = append(jobs, Job{EventID: fmt.Sprintf("near%d", i), Title: "Courier", Vector: testutil.Toward(q, 0.9, uint64(100+i))})
	}
	lx := NewLexicon(jobs)
	p := lx.Read("ai engineer")
	tcos := make([]float64, len(jobs))
	for i := range tcos {
		tcos[i] = 0.1
	}
	tcos[1], tcos[2] = titleGate+0.01, titleGate-0.01
	_, _, rel, near := lx.RetrieveNear(p, q, tcos)
	if _, ok := rel["agent"]; !ok || !near["agent"] {
		t.Errorf("agent builder: related %v near %v", ok, near["agent"])
	}
	if _, ok := rel["chef"]; ok || near["ai"] {
		t.Errorf("chef related %v, ai near %v", ok, near["ai"])
	}
}
