package search

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

func lexJobs() []Job {
	return []Job{
		{EventID: "ai", Title: "AI Engineer", Company: Company{Name: "Acme"}, Attrs: map[string]string{"country": "GB", "remote": "hybrid"}, Location: &Location{City: "London"}},
		{EventID: "ml", Title: "Machine Learning Engineer", Company: Company{Name: "Jane Street"}, Attrs: map[string]string{"country": "US", "remote": "remote"}},
		{EventID: "fe", Title: "Frontend Developer", Company: Company{Name: "Acme"}, Attrs: map[string]string{"country": "GB"}},
		{EventID: "fe2", Title: "Frontend Engineer", Company: Company{Name: "Data"}, Attrs: map[string]string{"country": "GB"}},
		{EventID: "de", Title: "Data Engineer", Company: Company{Name: "Other"}, Attrs: map[string]string{"country": "GB"}},
	}
}

// The query is read against the archive's own words: a misspelling
// becomes the nearest title word, a company and a place become filters.
func TestLexiconReadsTheQuery(t *testing.T) {
	jobs := lexJobs()
	// "data" is common in titles, so a company called Data is not read
	// into every "data engineer" query.
	for i := 0; i < commonTitleDF+1; i++ {
		jobs = append(jobs, Job{EventID: "d" + string(rune('a'+i)), Title: "Data Analyst"})
		jobs = append(jobs, Job{EventID: "i" + string(rune('a'+i)), Title: "Software Engineer Intern"})
		// London is in many titles but in more locations: still a place.
		jobs = append(jobs, Job{EventID: "l" + string(rune('a'+i)), Title: "Engineer London", Location: &Location{City: "London"}})
		jobs = append(jobs, Job{EventID: "m" + string(rune('a'+i)), Title: "Analyst", Location: &Location{City: "London"}})
	}
	// A posting whose location was parsed as "Intern" (2026-12-04: "ai engineer intern" searched a town called Intern).
	jobs = append(jobs, Job{EventID: "bad", Title: "Engineer", Location: &Location{City: "Intern"}})
	lx := NewLexicon(jobs)
	for _, c := range []struct {
		q, shown, company, city, country string
		remote                           bool
		terms                            string
	}{
		{q: "ai engeineer", shown: "ai engineer", terms: "ai engineer"},
		{q: "machne learning engineers", shown: "machine learning engineers", terms: "machine learning engineer"},
		{q: "acme frontend", company: "Acme", terms: "frontend"},
		{q: "jane street engineer remote", company: "Jane Street", remote: true, terms: "engineer"},
		{q: "data engineer uk", country: "GB", terms: "data engineer"},
		{q: "ai engineer london", city: "london", terms: "ai engineer"},
		{q: "ai engineer intern", terms: "ai engineer intern"},
		// Short words and words the archive knows are never "corrected".
		{q: "go engineer", terms: "go engineer"},
	} {
		p := lx.Read(c.q)
		if p.Shown != c.shown || p.Company != c.company || p.City != c.city || p.Country != c.country || (p.Mode == "remote") != c.remote || join(p.Terms) != c.terms {
			t.Errorf("%q read as %+v", c.q, p)
		}
	}
	if p := lx.Read("data engineer"); p.Company != "" {
		t.Fatalf("common word read as a company: %+v", p)
	}
}

func join(ws []string) string {
	s := ""
	for i, w := range ws {
		if i > 0 {
			s += " "
		}
		s += w
	}
	return s
}

func TestEditDistance(t *testing.T) {
	for _, c := range []struct {
		a, b string
		d    int
	}{{"engeineer", "engineer", 1}, {"fronted", "frontend", 1}, {"enigneer", "engineer", 1}, {"softwre", "software", 1}, {"cat", "dog", 3}} {
		if got := editDistance(c.a, c.b, 3); got != c.d {
			t.Errorf("%s/%s = %d, want %d", c.a, c.b, got, c.d)
		}
	}
}

// Search ranks by what was typed: a misspelt query embeds the corrected
// words and says so; a company it names filters; the dials only break
// ties, so steering hard does not reorder a clear query.
func TestSearchLetsTheQueryLead(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["ai engineer"] = q
	// The misspelt text embeds far from every AI job: only reading it as
	// "ai engineer" finds them.
	e.Embed.Vectors["ai engeineer"] = testutil.RandUnit(99)
	a := newArchive(e)
	for _, j := range []Job{
		{EventID: "ai", Title: "AI Engineer", Company: Company{Name: "Acme"}, Vector: testutil.Toward(q, 0.9, 5)},
		{EventID: "ai2", Title: "Applied AI Engineer", Company: Company{Name: "Globex"}, Vector: testutil.Toward(q, 0.85, 6)},
		{EventID: "sys", Title: "Systems Engineer", Company: Company{Name: "Initech"}, Vector: testutil.RandUnit(7)},
		{EventID: "bake", Title: "Baker", Company: Company{Name: "Acme"}, Vector: testutil.Toward(testutil.RandUnit(99), 0.95, 8)},
	} {
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	res, err := s.Search(ctx, "alice", Query{Text: "ai engeineer", All: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Read == nil || res.Read.Shown != "ai engineer" || len(res.Results) < 2 ||
		res.Results[0].EventID != "ai" || res.Results[1].EventID != "ai2" {
		t.Fatalf("typo: read %+v results %v", res.Read, ids2(res.Results))
	}
	res, err = s.Search(ctx, "alice", Query{Text: "acme ai engineer", All: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Read.Company != "Acme" || len(res.Results) != 2 || res.Results[0].EventID != "ai" {
		t.Fatalf("company: read %+v results %v", res.Read, ids2(res.Results))
	}
	plain, _ := s.Search(ctx, "alice", Query{Text: "ai engineer", All: true})
	steered, err := s.Search(ctx, "alice", Query{Text: "ai engineer", All: true, Weights: map[string]float64{"practical": 0.5, "security": 0.5}})
	if err != nil {
		t.Fatal(err)
	}
	if first2(plain.Results) != first2(steered.Results) || first2(plain.Results) != "ai ai2" {
		t.Fatalf("dials reordered the query: %v vs %v", ids2(plain.Results), ids2(steered.Results))
	}
}

func first2(rs []Result) string {
	if len(rs) < 2 {
		return ids2(rs)
	}
	return rs[0].EventID + " " + rs[1].EventID
}

func ids2(rs []Result) string {
	s := ""
	for _, r := range rs {
		s += r.EventID + " "
	}
	return s
}

// Related keeps titles holding the whole role phrase and leaves out ones
// sharing only one of its words or a level word: "ai engineer" is not a
// Graduate Software Engineer (search v4, 2026-12-05).
func TestLexiconRelatedNeedsThePhrase(t *testing.T) {
	jobs := []Job{
		{EventID: "eng", Title: "AI Engineer"},
		{EventID: "swe", Title: "Graduate Software Engineer"},
		{EventID: "expert", Title: "Tax AI Expert"},
		{EventID: "assoc", Title: "Associate"},
		{EventID: "intern", Title: "Marketing Intern"},
	}
	q := testutil.RandUnit(1)
	for i := range jobs {
		jobs[i].Vector = testutil.RandUnit(uint64(10 + i))
	}
	jobs = append(jobs, Job{EventID: "eng2", Title: "Applied AI Engineer", Vector: testutil.RandUnit(20)})
	// The vector's nearest relatedTop are other jobs, so only titles decide.
	for i := 0; i < relatedTop; i++ {
		jobs = append(jobs, Job{EventID: fmt.Sprintf("near%d", i), Title: "Engineer", Vector: testutil.Toward(q, 0.9, uint64(100+i))})
	}
	lx := NewLexicon(jobs)
	rel := lx.Related(lx.Read("ai engineer intern"), q)
	var got []string
	for _, j := range jobs[:5] {
		if _, ok := rel[j.EventID]; ok {
			got = append(got, j.EventID)
		}
	}
	if join(got) != "eng" {
		t.Fatalf("related %v, want eng", got)
	}
	if p := lx.Read("ai engineer intern"); p.RoleType != "internship" {
		t.Fatalf("level read as %q", p.RoleType)
	}
	if lx.Related(lx.Read("graduate"), nil) != nil {
		t.Fatal("a level word alone gated the query")
	}
}

// Places are read through the gazetteer and work modes from ingest's tag:
// an archived "city" that is not a place is never one, a short country
// code counts only last or after "in", and hybrid or onsite filter like
// remote.
func TestLexiconReadsPlacesThroughTheGazetteer(t *testing.T) {
	lx := NewLexicon([]Job{
		{EventID: "a", Title: "AI Engineer", Location: &Location{City: "London"}, Attrs: map[string]string{"country": "GB", "remote": "hybrid"}},
		{EventID: "b", Title: "Engineer", Location: &Location{City: "Deliveroo"}, Attrs: map[string]string{"country": "AI", "remote": "onsite"}},
		{EventID: "c", Title: "Engineer", Location: &Location{City: "Berlin"}, Attrs: map[string]string{"country": "DE", "remote": "remote"}},
	})
	for _, c := range []struct{ q, city, country, mode, terms string }{
		{q: "ai engineer london", city: "london", terms: "ai engineer"},
		{q: "engineer deliveroo", terms: "engineer deliveroo"},
		// "ai" is Anguilla's code and the archive has a job there, but it
		// is not last in the query.
		{q: "ai engineer", terms: "ai engineer"},
		{q: "data engineer uk", country: "GB", terms: "data engineer"},
		{q: "engineer united kingdom", country: "GB", terms: "engineer"},
		{q: "engineer in de", country: "DE", terms: "engineer"},
		{q: "engineer germany", country: "DE", terms: "engineer"},
		{q: "ai engineer hybrid", mode: "hybrid", terms: "ai engineer"},
		{q: "engineer onsite", mode: "onsite", terms: "engineer"},
	} {
		p := lx.Read(c.q)
		if p.City != c.city || p.Country != c.country || p.Mode != c.mode || join(p.Terms) != c.terms {
			t.Errorf("%q read as city %q country %q mode %q terms %v", c.q, p.City, p.Country, p.Mode, p.Terms)
		}
	}
}

// A lexicon extended with new jobs reads and ranks them as a full build
// would, and leaves the lexicon it came from as it was.
func TestLexiconExtend(t *testing.T) {
	base := lexJobs()
	for i := 0; i < 40; i++ { // one new job is under a twentieth
		base = append(base, Job{EventID: fmt.Sprintf("f%d", i), Title: "Analyst"})
	}
	lx := NewLexicon(base)
	more := append(slices.Clone(base), Job{EventID: "new", Title: "Compiler Engineer", Company: Company{Name: "Nordwind"},
		Location: &Location{City: "Leeds"}, Attrs: map[string]string{"country": "GB"}})
	ext, ok := lx.extend(more, time.Now())
	if !ok || ext == lx {
		t.Fatal("not extended")
	}
	full := NewLexicon(more)
	for _, q := range []string{"compiler engineer", "nordwind compiler", "compiler engineer leeds"} {
		a, b := ext.Read(q), full.Read(q)
		if a.Company != b.Company || a.City != b.City || join(a.Terms) != join(b.Terms) {
			t.Errorf("%q: extended %+v, full %+v", q, a, b)
		}
		ids, _ := ext.Hybrid(a, nil)
		if !slices.Contains(ids, "new") {
			t.Errorf("%q: new job not ranked: %v", q, ids)
		}
	}
	if _, ok := lx.pos["new"]; ok || lx.n != len(base) || lx.df["compiler"] != 0 {
		t.Fatal("extend changed the lexicon it came from")
	}
	if same, ok := ext.extend(more, time.Now()); !ok || same != ext {
		t.Fatal("nothing new should reuse the lexicon")
	}
	if _, ok := lx.extend(more, time.Now().Add(lexMaxAge+time.Minute)); ok {
		t.Fatal("an old lexicon should be built in full")
	}
	if _, ok := lx.extend(append(slices.Clone(base), Job{EventID: "a1"}, Job{EventID: "a2"}, Job{EventID: "a3"}), time.Now()); ok {
		t.Fatal("over a twentieth new should be built in full")
	}
}

func TestKthLargest(t *testing.T) {
	xs := []float64{0.3, -2, 0.9, 0.1, 0.9, 0.5, 0.7}
	for k, want := range map[int]float64{1: 0.9, 2: 0.9, 3: 0.7, 5: 0.3, 7: -2} {
		if got := kthLargest(xs, k); got != want {
			t.Errorf("k %d: %v, want %v", k, got, want)
		}
	}
}

// Retrieve's order is plain reciprocal-rank fusion as three stable sorts
// would give it (it merges two short lists instead of sorting all jobs),
// and its related set is Related's.
func TestRetrieveIsPlainFusion(t *testing.T) {
	var jobs []Job
	titles := []string{"AI Engineer", "Machine Learning Engineer", "Data Engineer", "AI Product Manager", "Barista", "Senior AI Engineer", "Platform Engineer"}
	for i := 0; i < 300; i++ {
		v := make([]float64, 4)
		v[i%4], v[(i+1)%4] = 1, float64(i%5)/5
		v, _ = vec.Normalize(v)
		if i%50 == 7 {
			v = nil // no vector ranks as cosine 0
		}
		jobs = append(jobs, Job{EventID: fmt.Sprintf("e%d", i), Title: titles[i%len(titles)], Company: Company{Name: fmt.Sprintf("Co %d", i%9)}, Vector: v})
	}
	lx := NewLexicon(jobs)
	q, _ := vec.Normalize([]float64{1, 0.2, 0, 0.1})
	rank := func(score []float64, keep func(float64) bool) []int {
		var ord []int
		for n := range score {
			if keep(score[n]) {
				ord = append(ord, n)
			}
		}
		slices.SortStableFunc(ord, func(a, b int) int { return cmp.Compare(score[b], score[a]) })
		r := make([]int, len(score))
		for k, n := range ord {
			r[n] = k + 1
		}
		return r
	}
	for _, text := range []string{"ai engineer", "barista", "senior engineer", "nothing here"} {
		p := lx.Read(text)
		cos, lex := make([]float64, len(jobs)), make([]float64, len(jobs))
		for n, j := range jobs {
			if len(j.Vector) == len(q) {
				cos[n] = vec.Dot(j.Vector, q)
			}
			lex[n] = lx.bm25(p, n)
		}
		rv, rl := rank(cos, func(float64) bool { return true }), rank(lex, func(x float64) bool { return x > 0 })
		fused := make([]float64, len(jobs))
		order := make([]int, len(jobs))
		for n := range jobs {
			fused[n], order[n] = 1/float64(rrfK+rv[n]), n
			if rl[n] > 0 {
				fused[n] += 1 / float64(rrfK+rl[n])
			}
		}
		slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(fused[b], fused[a]) })
		ids, scores, rel := lx.Retrieve(p, q)
		for k, n := range order {
			if ids[k] != jobs[n].EventID || math.Abs(scores[k]-fused[n]) > 1e-12 {
				t.Fatalf("%q at %d: %s %v, want %s %v", text, k, ids[k], scores[k], jobs[n].EventID, fused[n])
			}
		}
		if want := lx.Related(p, q); !maps.EqualFunc(rel, want, slices.Equal) || (rel == nil) != (want == nil) {
			t.Errorf("%q: Retrieve's related is not Related's", text)
		}
	}
}

// The last word, typed in part, reads as the title word it starts; a word
// already in titles stays as typed, and only the last word is completed.
func TestReadCompletesTheLastWord(t *testing.T) {
	var jobs []Job
	add := func(title string, n int) {
		for i := 0; i < n; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("%s%d", title, i), Title: title, Company: Company{Name: "Acme"}})
		}
	}
	add("Machine Learning Engineer", 20)
	add("Lean Manufacturing Lead", 6)
	add("Infra Engineer", 6)
	add("Infrastructure Engineer", 30)
	add("Data Analyst", 8)
	lx := NewLexicon(jobs)
	for q, want := range map[string]string{
		"machine learn": "machine learning", // not corrected to "lean"
		"infra":         "infra",            // a word of its own
		"data analy":    "data analyst",
		"learn machine": "lean machine", // not last: typo correction as before
		"ml":            "ml",           // too short to complete
	} {
		p := lx.Read(q)
		if got := strings.Join(p.Terms, " "); got != want {
			t.Errorf("%q read %q, want %q", q, got, want)
		}
	}
	if p := lx.Read("machine learn"); p.Text != "machine learning" || p.Shown != "machine learning" {
		t.Errorf("completion not embedded and shown: text %q shown %q", p.Text, p.Shown)
	}
}

// The role is the phrase titles hold together, never the commonest word
// alone, in any field: "ai engineer" read as "engineer" listed IT, iOS and
// QA engineers (2026-12-05). Words that form no phrase are separate concepts
// and the broadest is the role; level words never are.
func TestReadRoleIsThePhrase(t *testing.T) {
	var jobs []Job
	add := func(title string, n int) {
		for i := 0; i < n; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("%s-%d", title, i), Title: title})
		}
	}
	add("Software Engineer", 40)
	add("IT Engineer", 10)
	add("AI Engineer", 12)
	add("Data Analyst", 4)
	add("Business Analyst", 20)
	add("Product Designer", 2)
	add("Graphic Designer", 9)
	add("Quantitative Researcher", 2)
	add("Rust Developer", 2)
	add("Developer", 30)
	add("React Engineer", 2)
	add("Fintech Software Engineer", 1)
	add("AI Engineer Startup", 1)
	add("Frontend Engineer", 2)
	add("Product Manager", 3)
	add("Backend Engineer", 5)
	add("Assistant - Go.Compare", 1)
	add("Backend Go Engineer", 1)
	q := testutil.RandUnit(1)
	for i := range jobs {
		jobs[i].Vector = testutil.RandUnit(uint64(10 + i))
	}
	// The vector's nearest relatedTop are other jobs, so only titles decide.
	for i := 0; i < relatedTop; i++ {
		jobs = append(jobs, Job{EventID: fmt.Sprintf("near%d", i), Title: "Courier", Vector: testutil.Toward(q, 0.9, uint64(1000+i))})
	}
	lx := NewLexicon(jobs)
	for q, want := range map[string]string{
		"ai engineer":               "ai engineer",
		"graduate ai engineer":      "ai engineer",
		"junior data analyst":       "data analyst",
		"product designer":          "product designer",
		"quantitative researcher":   "quantitative researcher",
		"rust developer":            "rust developer",
		"fintech software engineer": "software engineer",
		"frontend react":            "frontend",
		"ai engineer startup":       "ai engineer",
		"product manager":           "product manager",
		"backend go":                "backend",
		"graduate":                  "",
	} {
		if got := lx.Read(q).Role; got != want {
			t.Errorf("%q: role %q, want %q", q, got, want)
		}
	}
	rel := lx.Related(lx.Read("junior data analyst"), q)
	if _, ok := rel["Business Analyst-0"]; ok {
		t.Error("business analyst read as a data analyst")
	}
	if m, ok := rel["Data Analyst-0"]; !ok || join(m) != "data analyst" {
		t.Errorf("data analyst matched %v %v", ok, m)
	}
}

// A role phrase covers its synonym runs: "ai engineer" is also an ML or
// Machine Learning Engineer, "swe" a Software Engineer, and those rank
// with the typed phrase, above titles holding only its common word.
func TestRoleSynonyms(t *testing.T) {
	var jobs []Job
	add := func(id, title string) { jobs = append(jobs, Job{EventID: id, Title: title}) }
	add("ai", "AI Engineer")
	add("ml", "ML Engineer")
	add("mle", "Machine Learning Engineer")
	add("swe", "Software Engineer")
	add("sre", "Site Reliability Engineer")
	add("fe", "Front End Developer")
	add("fe2", "Frontend Developer")
	for i := 0; i < 30; i++ {
		add(fmt.Sprintf("it%d", i), "IT Engineer")
	}
	q := testutil.RandUnit(1)
	for i := range jobs {
		jobs[i].Vector = testutil.RandUnit(uint64(10 + i))
	}
	for i := 0; i < relatedTop; i++ {
		jobs = append(jobs, Job{EventID: fmt.Sprintf("near%d", i), Title: "Courier", Vector: testutil.Toward(q, 0.9, uint64(1000+i))})
	}
	lx := NewLexicon(jobs)
	for _, c := range []struct{ q, role, related string }{
		{"ai engineer", "ai engineer", "ai ml mle"},
		{"machine learning engineer", "machine learning engineer", "ai ml mle"},
		{"swe", "swe", "swe"},
		{"sre", "sre", "sre"},
		{"frontend developer", "frontend developer", "fe fe2"},
	} {
		p := lx.Read(c.q)
		if p.Role != c.role {
			t.Errorf("%q: role %q, want %q", c.q, p.Role, c.role)
		}
		rel := lx.Related(p, q)
		var got []string
		for _, j := range jobs[:37] {
			if _, ok := rel[j.EventID]; ok {
				got = append(got, j.EventID)
			}
		}
		if strings.Join(got, " ") != c.related {
			t.Errorf("%q: related %v, want %s", c.q, got, c.related)
		}
	}
	p := lx.Read("ai engineer")
	if also := p.Also(); len(also) < 2 || also[0] != "ml engineer" || also[1] != "machine learning engineer" {
		t.Errorf("also %v", also)
	}
	if m := lx.Related(p, q)["mle"]; strings.Join(m, " ") != "engineer machine learning" {
		t.Errorf("mle matched %v", m)
	}
	bm := lx.lexScorer(p)
	if ai, ml, it := bm(lx.pos["ai"]), bm(lx.pos["ml"]), bm(lx.pos["it0"]); !(ai > ml && ml > 2*it) {
		t.Errorf("bm25 ai %.2f ml %.2f it %.2f", ai, ml, it)
	}
}

// search-health-1206: a job whose vector is near the query but whose title is another role (Data Engineer for "data
// analyst", a ServiceNow Developer for "frontend developer", a Frontend Engineer for "backend go") was listed among the
// role's jobs. Admission by vector rank alone now needs the title to hold the role's head word and another of its words.
func TestRelatedVectorRankAloneDoesNotAdmitAnotherRole(t *testing.T) {
	cases := []struct {
		query string
		wrong []string
		right []string
	}{
		{"data analyst", []string{"Data Engineer", "Platform Engineer"}, []string{"Data Analyst", "Graduate Data Analyst"}},
		{"quant developer", []string{"Data Engineer", "Backend Developer"}, []string{"Quant Developer"}},
		{"frontend developer", []string{"ServiceNow Developer", "Android Developer"}, []string{"Frontend Developer"}},
		{"devops", []string{"ServiceNow Developer", "Cloud Support Associate"}, []string{"DevOps Engineer"}},
		{"backend go", []string{"Frontend Engineer", "Mobile Engineer"}, []string{"Backend Engineer (Go)"}},
		{"embedded engineer", []string{"Network Engineer", "Firmware Tester"}, []string{"Embedded Engineer", "Embedded Software Engineer"}},
	}
	for _, c := range cases {
		q := testutil.RandUnit(1)
		var jobs []Job
		for i, ti := range append(append([]string{}, c.wrong...), c.right...) {
			// Every title's vector sits among the query's nearest: the vector cannot tell them apart.
			jobs = append(jobs, Job{EventID: fmt.Sprintf("j%d", i), Title: ti, Vector: testutil.Toward(q, 0.95, uint64(40+i))})
		}
		for i := 0; i < 20; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("far%d", i), Title: "Office Manager", Vector: testutil.RandUnit(uint64(500 + i))})
		}
		lx := NewLexicon(jobs)
		rel := lx.Related(lx.Read(c.query), q)
		if rel == nil {
			t.Fatalf("%q: no gate", c.query)
		}
		for i, ti := range c.wrong {
			if _, ok := rel[fmt.Sprintf("j%d", i)]; ok {
				t.Errorf("%q admitted %q by vector rank", c.query, ti)
			}
		}
		for i, ti := range c.right {
			if _, ok := rel[fmt.Sprintf("j%d", len(c.wrong)+i)]; !ok {
				t.Errorf("%q dropped %q", c.query, ti)
			}
		}
	}
}

// Each testdata "never" title, as a job whose vector is among the query's nearest, is not a related job of that query,
// and each "keep" title is. Run twice: without title vectors, and with every fixture title within titleGate of the role
// in meaning, as "Data Engineer" was of "data analyst" live (search-precision-1207).
func TestEvalNeverShownTitlesAreNotRelated(t *testing.T) {
	never := loadNever(t)
	if len(never) < 12 {
		t.Fatalf("%d never entries", len(never))
	}
	lit := strings.NewReplacer("^", "", "$", "")
	for _, n := range never {
		q := testutil.RandUnit(2)
		var jobs []Job
		for i, pat := range n.Never {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("n%d", i), Title: lit.Replace(pat), Vector: testutil.Toward(q, 0.95, uint64(70+i))})
		}
		for i, pat := range n.Keep {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("k%d", i), Title: lit.Replace(pat), Vector: testutil.Toward(q, 0.95, uint64(170+i))})
		}
		fixtures := len(jobs)
		for i := 0; i < 12; i++ { // engineer is the archive's common noun, so the role word is the other one
			jobs = append(jobs, Job{EventID: fmt.Sprintf("swe%d", i), Title: "Software Engineer", Vector: testutil.RandUnit(uint64(300 + i))})
		}
		// The archive holds the role itself, so the query reads as a role phrase.
		jobs = append(jobs, Job{EventID: "role", Title: strings.Join(strings.Fields(strings.Title(n.Q)), " "), Vector: testutil.Toward(q, 0.95, 99)})
		for i := 0; i < 20; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("far%d", i), Title: "Office Manager", Vector: testutil.RandUnit(uint64(900 + i))})
		}
		lx := NewLexicon(jobs)
		p := lx.Read(n.Q)
		near := make([]float64, len(jobs))
		for i := range fixtures {
			near[i] = 0.95
		}
		for _, tcos := range [][]float64{nil, near} {
			rel, _ := lx.relatedNear(p, lx.cosines(q), tcos)
			for i, pat := range n.Never {
				if _, ok := rel[fmt.Sprintf("n%d", i)]; ok {
					t.Errorf("%q lists %q (title vectors %v)", n.Q, lit.Replace(pat), tcos != nil)
				}
			}
			for i, pat := range n.Keep {
				if _, ok := rel[fmt.Sprintf("k%d", i)]; !ok {
					t.Errorf("%q drops %q (title vectors %v)", n.Q, lit.Replace(pat), tcos != nil)
				}
			}
		}
	}
}

// SR-2b follow-ups: the head gate keeps what the live eval's true positives need (search-health-1206).
func TestRelatedHeadGateKeepsTruePositives(t *testing.T) {
	cases := []struct {
		query string
		keep  []string // admitted by vector rank (all sit among the query's nearest)
		drop  []string
	}{
		// An unfinished or abbreviated head counts as the head: dev is a developer or an engineer.
		{"frontend dev", []string{"Frontend Developer", "Frontend Engineer"}, []string{"Backend Engineer"}},
		{"ml eng", []string{"ML Engineer", "Machine Learning Engineer"}, []string{"Office Manager"}},
		// A scheme is not a role: no head, so nothing is gated by one.
		{"technology graduate scheme", []string{"Technology Graduate Scheme", "Graduate Programme, Digital"}, nil},
		{"graduate programme", []string{"Graduate Programme, Finance", "Early Careers Scheme"}, nil},
	}
	for _, c := range cases {
		q := testutil.RandUnit(3)
		var jobs []Job
		for i, ti := range append(append([]string{}, c.keep...), c.drop...) {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("j%d", i), Title: ti, Vector: testutil.Toward(q, 0.95, uint64(60+i))})
		}
		for i := 0; i < 20; i++ {
			jobs = append(jobs, Job{EventID: fmt.Sprintf("far%d", i), Title: "Office Manager", Vector: testutil.RandUnit(uint64(700 + i))})
		}
		lx := NewLexicon(jobs)
		rel := lx.Related(lx.Read(c.query), q)
		if rel == nil && len(c.drop) == 0 {
			continue // no gate at all keeps everything
		}
		for i, ti := range c.keep {
			if _, ok := rel[fmt.Sprintf("j%d", i)]; !ok {
				t.Errorf("%q dropped %q", c.query, ti)
			}
		}
		for i, ti := range c.drop {
			if _, ok := rel[fmt.Sprintf("j%d", len(c.keep)+i)]; ok {
				t.Errorf("%q admitted %q", c.query, ti)
			}
		}
	}
}

// A title near the role in meaning keeps the head-only admission: "Research Scientist" for "applied scientist".
func TestRelatedHeadOnlyNeedsNearTitle(t *testing.T) {
	q := testutil.RandUnit(4)
	jobs := []Job{
		{EventID: "role", Title: "Applied Scientist", Vector: testutil.Toward(q, 0.95, 1)},
		{EventID: "near", Title: "Research Scientist", Vector: testutil.Toward(q, 0.95, 2)},
		{EventID: "far", Title: "Data Scientist", Vector: testutil.Toward(q, 0.95, 3)},
	}
	lx := NewLexicon(jobs)
	p := lx.Read("applied scientist")
	tcos := []float64{1, 0.84, 0.6}
	rel, _ := lx.relatedNear(p, lx.cosines(q), tcos)
	if _, ok := rel["near"]; !ok {
		t.Errorf("a near title was dropped: %v", rel)
	}
	if _, ok := rel["far"]; ok {
		t.Errorf("a far title was admitted: %v", rel)
	}
}
