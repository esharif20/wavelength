package verdict

import (
	"math/rand/v2"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func unitVec(r *rand.Rand) []float64 {
	v := make([]float64, vec.Dim)
	for i := range v {
		v[i] = r.NormFloat64()
	}
	u, _ := vec.Normalize(v)
	return u
}

// Radar v2: an own dial boosts, it never gates. Raising one from 0 never
// hides a job that was shown, and a job near its phrase gets past the
// field rule.
func TestRaisingOwnDialNeverHides(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 12))
	mean := unitVec(r)
	phrase := unitVec(r)
	sp := []store.Spoke{{ID: "own:ai", Phrase: phrase}}
	rules := &store.Rules{Fields: []string{"software"}}
	at := func(w float64) *Judge {
		return New(Profile{Rules: rules, Mean: mean, Spokes: sp, Weights: map[string]float64{"own:ai": w}})
	}
	off, on := at(0), at(0.4)
	rescued := 0
	for i := 0; i < 400; i++ {
		v := unitVec(r)
		if i%3 == 0 {
			for k := range v {
				v[k] = mean[k] + phrase[k] + 0.3*v[k]
			}
			v, _ = vec.Normalize(v)
		}
		field := []string{"software", "non_tech", "data"}[(i/3)%3]
		job := Job{Title: "Associate", Attrs: map[string]string{"field": field}, Vector: v}
		before, after := off.Judge(job), on.Judge(job)
		if before.Show && !after.Show {
			t.Fatalf("job %d (%s) hidden by raising the dial: %s", i, field, after.Reason)
		}
		if after.Reason == RuleInterest {
			t.Fatalf("job %d gated by interest", i)
		}
		if i%3 == 0 && field != "software" {
			if !after.Show {
				t.Fatalf("job %d near the phrase still removed by %s", i, after.Reason)
			}
			rescued++
		}
	}
	if rescued == 0 {
		t.Fatal("no near-phrase job outside the allowed field was tried")
	}
}
