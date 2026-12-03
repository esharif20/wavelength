package families

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/search"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

var now = time.Date(2026, 12, 3, 4, 0, 0, 0, time.UTC)

func randUnit(r *rand.Rand) []float64 {
	v := make([]float64, vec.Dim)
	for i := range v {
		v[i] = r.NormFloat64()
	}
	u, _ := vec.Normalize(v)
	return u
}

// near is a unit vector about 0.9 cosine from c.
func near(c []float64, r *rand.Rand) []float64 {
	n := randUnit(r)
	x := make([]float64, vec.Dim)
	for i := range x {
		x[i] = 0.9*c[i] + 0.45*n[i]
	}
	u, _ := vec.Normalize(x)
	return u
}

type kind struct {
	titles []string
	skills []string
	// fresh are skills only this week's ads name.
	fresh []string
	n     int
}

// archive is 30 days of fictional jobs in three kinds, each around its own
// direction. A third of each kind is posted this week.
func archive() []search.Job {
	kinds := []kind{
		{[]string{"Data Analyst", "Senior Data Analyst", "Data Analyst - Insights (Hybrid)", "Junior Data Analyst"},
			[]string{"SQL", "Python", "Tableau", "Excel", "Statistics", "Power BI", "dbt", "Looker"}, []string{"Snowflake"}, 30},
		{[]string{"Backend Engineer", "Senior Backend Engineer - Payments", "Backend Engineer (Go)", "Staff Backend Engineer"},
			[]string{"Go", "PostgreSQL", "Kubernetes", "AWS", "gRPC", "Docker", "Kafka", "Terraform"}, []string{"Rust"}, 26},
		{[]string{"Machine Learning Engineer", "Senior Machine Learning Engineer", "Machine Learning Engineer, Ranking", "ML Engineer"},
			[]string{"Python", "PyTorch", "MLOps", "Kubernetes", "SQL", "Spark", "TensorFlow", "Airflow"}, []string{"LLM"}, 22},
	}
	r := rand.New(rand.NewPCG(1, 2))
	var out []search.Job
	for k, kd := range kinds {
		c := randUnit(r)
		for i := 0; i < kd.n; i++ {
			week := i%3 == 0
			age := time.Duration(8+i%20) * 24 * time.Hour
			if week {
				age = time.Duration(1+i%6) * 24 * time.Hour
			}
			sk := []string{kd.skills[i%8], kd.skills[(i+1)%8], kd.skills[(i+2)%8], kd.skills[0]}
			if week {
				sk = append(sk, kd.fresh...)
			}
			out = append(out, search.Job{EventID: fmt.Sprintf("k%d-%02d", k, i), Title: kd.titles[i%len(kd.titles)],
				Company:     search.Company{ID: fmt.Sprintf("co%d", i%7), Name: fmt.Sprintf("Fictional Co %d", i%7)},
				PublishedAt: now.Add(-age).Format(time.RFC3339), Lifecycle: "opened", Skills: sk, Vector: near(c, r)})
		}
	}
	return out
}

func TestClusterNamesFamiliesFromTheirTitles(t *testing.T) {
	jobs := archive()
	b := &Builder{Now: func() time.Time { return now }}
	b.Recent = func(context.Context, int) ([]search.Job, error) { return jobs, nil }
	set := b.Build(context.Background(), jobs)
	var names []string
	for _, f := range set.Families {
		names = append(names, fmt.Sprintf("%s:%d", f.Name, f.Jobs))
	}
	t.Logf("%v", names)
	want := []string{"Data Analyst:30", "Backend Engineer:26", "Machine Learning Engineer:22"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("families %v, want %v", names, want)
	}
	f := set.Families[0]
	if f.Model || set.Calls != 0 {
		t.Fatal("no model was given")
	}
	if f.Must[0].Skill != "SQL" || f.Must[0].Jobs != 30 || len(f.Must) > MaxMust {
		t.Fatalf("must %+v", f.Must)
	}
	if len(f.Rising) == 0 || f.Rising[0] != "Snowflake" {
		t.Fatalf("rising %v", f.Rising)
	}
	sum := 0
	for _, n := range f.Trend {
		sum += n
	}
	if len(f.Trend) != TrendDays || sum != 30 || f.Week != 10 {
		t.Fatalf("trend %v week %d", f.Trend, f.Week)
	}
}

type fakeModel struct {
	mu    sync.Mutex
	asked []Ask
	picks func(a Ask) Picks
}

func (m *fakeModel) Name() string { return "fake" }
func (m *fakeModel) Pick(_ context.Context, a Ask) (Picks, Usage, error) {
	m.mu.Lock()
	m.asked = append(m.asked, a)
	m.mu.Unlock()
	return m.picks(a), Usage{In: 900, Out: 60}, nil
}

type fakeBudget struct {
	mu    sync.Mutex
	days  map[string]int
	spent int64
}

func (f *fakeBudget) Reserve(_ context.Context, day string, cap int, _ string, worst, ceiling int64, _ string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.days[day] >= cap {
		return "daily", nil
	}
	if f.spent+worst > ceiling {
		return "month", nil
	}
	f.days[day]++
	f.spent += worst
	return "ok", nil
}
func (f *fakeBudget) Settle(context.Context, string, string, int64) error { return nil }

func cost(_ string, in, out int) (int64, bool) { return int64(in + 4*out), true }

// The model chooses from the ads' own skills: a pick the ads never name is
// dropped, counts come from the ads, and a "rising" pick that did not rise
// is dropped. It sees ad text only.
func TestBuildChecksTheModelsPicksAgainstTheAds(t *testing.T) {
	jobs := archive()
	m := &fakeModel{picks: func(a Ask) Picks {
		var must []string
		for _, s := range a.Skills[:7] {
			must = append(must, strings.ToLower(s.Skill))
		}
		return Picks{Must: append([]string{"Telepathy"}, must...), Rising: []string{a.Skills[1].Skill, "Telepathy", a.Skills[len(a.Skills)-1].Skill}}
	}}
	bud := &fakeBudget{days: map[string]int{}}
	b := &Builder{Blob: blob.NewMem(), Model: m, Budget: bud, Cost: cost, Ceiling: 1e9, MaxOutput: 512, Now: func() time.Time { return now }}
	b.Recent = func(context.Context, int) ([]search.Job, error) { return jobs, nil }
	set, built, err := b.Daily(context.Background(), false)
	if err != nil || !built {
		t.Fatal(err)
	}
	if set.Calls != 3 || len(m.asked) != 3 {
		t.Fatalf("calls %d asked %d", set.Calls, len(m.asked))
	}
	for _, f := range set.Families {
		if !f.Model || len(f.Must) != 7 {
			t.Fatalf("%s must %+v", f.Name, f.Must)
		}
		for _, s := range f.Must {
			if s.Skill == "Telepathy" || s.Jobs == 0 || strings.ToLower(s.Skill) == s.Skill && s.Skill != "dbt" {
				t.Fatalf("%s: unchecked pick %+v", f.Name, s)
			}
		}
		for _, r := range f.Rising {
			if r == "Telepathy" {
				t.Fatalf("%s rising %v", f.Name, f.Rising)
			}
		}
		t.Logf("%s must=%v rising=%v", f.Name, f.Must, f.Rising)
	}
	for _, a := range m.asked {
		p := Prompt(a)
		if len(a.Titles) == 0 || len(a.Skills) == 0 || strings.Contains(p, "CV") {
			t.Fatalf("prompt %q", p)
		}
	}
	// Built today: the next call reads it back and calls nothing.
	if _, built, _ := b.Daily(context.Background(), false); built || len(m.asked) != 3 {
		t.Fatal("rebuilt the same day")
	}
}

// At most MaxCalls a day, however often it is forced; past the cap the
// counts alone pick the skills.
func TestBuildStaysInsideTheDailyCallCap(t *testing.T) {
	jobs := archive()
	m := &fakeModel{picks: func(a Ask) Picks {
		var must []string
		for _, s := range a.Skills[:6] {
			must = append(must, s.Skill)
		}
		return Picks{Must: must}
	}}
	bud := &fakeBudget{days: map[string]int{}}
	b := &Builder{Blob: blob.NewMem(), Model: m, Budget: bud, Cost: cost, Ceiling: 1e9, MaxOutput: 512, Now: func() time.Time { return now }}
	b.Recent = func(context.Context, int) ([]search.Job, error) { return jobs, nil }
	total, fallback := 0, 0
	for i := 0; i < 6; i++ {
		set, _, err := b.Daily(context.Background(), true)
		if err != nil {
			t.Fatal(err)
		}
		total += set.Calls
		for _, f := range set.Families {
			if !f.Model {
				fallback++
				if len(f.Must) == 0 {
					t.Fatal("a family past the cap has no skills")
				}
			}
		}
	}
	if total != MaxCalls || len(m.asked) != MaxCalls || fallback != 6*3-MaxCalls {
		t.Fatalf("calls %d asked %d fallback %d", total, len(m.asked), fallback)
	}
}

func TestNameDropsLevelsAndQualifiers(t *testing.T) {
	for in, want := range map[string][]string{
		"Senior Backend Engineer - Payments (Remote)": {"backend", "engineer"},
		"ML Engineer II, Ranking":                     {"ml", "engineer"},
		"Graduate Software Engineer 2026":             {"software", "engineer"},
	} {
		if got := titleWords(in); strings.Join(got, " ") != strings.Join(want, " ") {
			t.Errorf("%q -> %v, want %v", in, got, want)
		}
	}
	if titleCase("machine learning engineer") != "Machine Learning Engineer" || titleCase("ml ops") != "ML Ops" {
		t.Fatal(titleCase("ml ops"))
	}
}
