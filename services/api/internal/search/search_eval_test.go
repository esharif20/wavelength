package search

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"cloud.google.com/go/storage"

	"github.com/esharif20/wavelength/services/api/internal/blob"
	"github.com/esharif20/wavelength/services/api/internal/embed"
	"github.com/esharif20/wavelength/services/api/internal/steer"
	"github.com/esharif20/wavelength/services/api/internal/store"
	"github.com/esharif20/wavelength/services/api/internal/testutil"
	"github.com/esharif20/wavelength/services/api/internal/vec"
	"github.com/esharif20/wavelength/services/api/internal/verdict"
)

// evalQuery is one query of testdata/search_eval.json: a relevance rule,
// never a list of results, so the set outlives any archive.
type evalQuery struct {
	Q       string   `json:"q"`
	Kind    string   `json:"kind"`
	Title   []string `json:"title"`
	Company string   `json:"company"`
	Country string   `json:"country"`
	Remote  string   `json:"remote"`
	Exact   string   `json:"exact"`
	// RoleTypes are the level chips the query runs with (Graduate +
	// Junior); the corpus is the jobs those chips, plus a level the query
	// names, allow.
	RoleTypes []string `json:"role_types"`
	title     []*regexp.Regexp
}

// neverShown are titles a query's role jobs must not hold (search-health-1206: a Data Engineer listed for "data analyst"),
// and Keep titles they must (the role's synonyms, so tightening the gate keeps its recall).
type neverShown struct {
	Q     string   `json:"q"`
	Never []string `json:"never"`
	Keep  []string `json:"keep"`
}

func loadNever(t *testing.T) []neverShown {
	t.Helper()
	b, err := os.ReadFile("testdata/search_eval.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Never []neverShown }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f.Never
}

func loadEval(t *testing.T) []evalQuery {
	t.Helper()
	b, err := os.ReadFile("testdata/search_eval.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Queries []evalQuery }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for i := range f.Queries {
		for _, p := range f.Queries[i].Title {
			re, err := regexp.Compile("(?i)" + p)
			if err != nil {
				t.Fatalf("%q: %v", f.Queries[i].Q, err)
			}
			f.Queries[i].title = append(f.Queries[i].title, re)
		}
	}
	return f.Queries
}

func collapse(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// relevant is the query's rule applied to one job.
func (q evalQuery) relevant(j Job) bool {
	if q.Exact != "" {
		return collapse(j.Title) == collapse(q.Exact)
	}
	for _, re := range q.title {
		if !re.MatchString(j.Title) {
			return false
		}
	}
	if q.Company != "" && collapse(j.Company.Name) != collapse(q.Company) {
		return false
	}
	if q.Country != "" && j.Attrs["country"] != q.Country {
		return false
	}
	if q.Remote != "" && j.Attrs["remote"] != q.Remote {
		return false
	}
	return true
}

// evalMetrics scores one ranking: precision and nDCG over the first 10
// (binary gains, ideal = min(10, relevant in the archive)) and the
// reciprocal rank of the first relevant job.
func evalMetrics(q evalQuery, ranked []Job, inArchive int) (p10, ndcg, mrr float64) {
	var dcg, ideal float64
	for i := 0; i < 10 && i < len(ranked); i++ {
		if q.relevant(ranked[i]) {
			p10++
			dcg += 1 / math.Log2(float64(i+2))
		}
	}
	for i := 0; i < 10 && i < inArchive; i++ {
		ideal += 1 / math.Log2(float64(i+2))
	}
	for i, j := range ranked {
		if q.relevant(j) {
			mrr = 1 / float64(i+1)
			break
		}
	}
	if ideal > 0 {
		ndcg = dcg / ideal
	}
	return p10 / 10, ndcg, mrr
}

// The set covers what the owner types: plain roles, typos, role + place,
// role + company, a company alone and exact titles.
func TestSearchEvalSetIsWellFormed(t *testing.T) {
	qs := loadEval(t)
	if len(qs) < 25 {
		t.Fatalf("%d queries, want at least 25", len(qs))
	}
	kinds := map[string]int{}
	seen := map[string]bool{}
	for _, q := range qs {
		kinds[q.Kind]++
		if seen[q.Q] {
			t.Errorf("duplicate %q", q.Q)
		}
		seen[q.Q] = true
		if q.Exact == "" && len(q.title) == 0 && q.Company == "" {
			t.Errorf("%q has no rule", q.Q)
		}
	}
	for _, k := range []string{"role", "typo", "role+place", "role+company", "exact", "prefix"} {
		if kinds[k] < 2 {
			t.Errorf("kind %s: %d queries", k, kinds[k])
		}
	}
	// The rule itself: a matching job is relevant, a near miss is not.
	ai := qs[0]
	if !ai.relevant(Job{Title: "Applied AI Engineer"}) || ai.relevant(Job{Title: "Systems Engineer"}) {
		t.Fatal("ai engineer rule")
	}
}

// The owner's two live queries (2026-12-04), Graduate and Junior on and
// rules on, on a fictional archive shaped like the live one: the level
// rule removes almost every London AI job, and what is left must still be
// the role the query names. The live eval above ranks the whole archive
// and never runs the rules, so it missed both.
func TestSearchEvalWithLevelChips(t *testing.T) {
	ctx := context.Background()
	e := testutil.New()
	if _, err := e.Core.UploadCV(ctx, "alice", "\\begin{document}x\\end{document}"); err != nil {
		t.Fatal(err)
	}
	q := testutil.RandUnit(42)
	e.Embed.Vectors["ai engineer"] = q
	e.Embed.Vectors["ai engineer intern"] = q
	a := newArchive(e)
	london := &Location{City: "London"}
	put := func(j Job) {
		t.Helper()
		j.Location, j.Attrs = london, map[string]string{"country": "GB"}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	// Senior AI roles fill the vector's top relatedTop; the level rule
	// removes them all.
	for i := 0; i < relatedTop+50; i++ {
		put(Job{EventID: fmt.Sprintf("senior%d", i), Title: "Senior AI Engineer", Vector: testutil.Toward(q, 0.9, uint64(100+i))})
	}
	// An Associate at an AI company is close in vector (its ad is about
	// AI) but names no role the query does.
	put(Job{EventID: "associate", Title: "Associate", Vector: testutil.Toward(q, 0.85, 1)})
	put(Job{EventID: "analyst", Title: "Graduate Analyst", Vector: testutil.Toward(q, 0.5, 2)})
	put(Job{EventID: "grad", Title: "Graduate Software Engineer", Vector: testutil.Toward(q, 0.7, 3)})
	put(Job{EventID: "junior-ai", Title: "Junior AI Engineer", Vector: testutil.Toward(q, 0.6, 5)})
	put(Job{EventID: "intern", Title: "AI Engineer Intern", Vector: testutil.Toward(q, 0.88, 4)})
	s := &Service{Profiles: &Profiles{Store: e.Store, Blob: e.Blob, Concepts: testutil.Concepts()}, Archive: a, Embed: e.Embed, Concepts: testutil.Concepts()}
	chips := []string{"graduate", "junior"}
	ids := func(rs []Result) []string {
		var out []string
		for _, r := range rs {
			out = append(out, r.EventID)
		}
		return out
	}

	// split is the shown jobs of the query's role, then those of other
	// roles, in order.
	split := func(res Response) (role, other []Result) {
		for _, r := range append(res.Results, res.Older...) {
			switch {
			case r.Outcome == OutcomeRemoved:
			case r.OtherRole:
				other = append(other, r)
			default:
				if len(other) > 0 {
					t.Errorf("%s of the role listed after another role", r.EventID)
				}
				role = append(role, r)
			}
		}
		return role, other
	}
	// The role read from the query is a guess: other roles are listed
	// after the role's jobs, and left out only once the chip is confirmed.
	for _, c := range []struct {
		all       bool
		confirm   []string
		other     string
		unrelated int
	}{{false, nil, "grad analyst", 2}, {true, nil, "grad analyst", 3}, {false, []string{KindRole}, "", 3}, {true, []string{KindRole}, "", 3}} {
		res, err := s.Search(ctx, "alice", Query{Text: "ai engineer London", RoleTypes: &chips, All: c.all, Confirm: c.confirm})
		if err != nil {
			t.Fatal(err)
		}
		role, other := split(res)
		// The AI engineer is the role even with a lower vector score; a
		// Graduate Software Engineer is not (search v4: the role is the
		// phrase, not its commonest word).
		if got := ids(role); strings.Join(got, " ") != "junior-ai" {
			t.Errorf("%+v: ai engineer London showed %v, want junior-ai", c, got)
		}
		if got := strings.Join(ids(other), " "); got != c.other {
			t.Errorf("%+v: other roles %q, want %q", c, got, c.other)
		}
		if len(role) == 1 && strings.Join(role[0].Matched, " ") != "ai engineer" {
			t.Errorf("matched %v", role[0].Matched)
		}
		if res.Unrelated != c.unrelated {
			t.Errorf("%+v: unrelated %d, want %d", c, res.Unrelated, c.unrelated)
		}
		want := Chip{Kind: KindRole, Value: "ai engineer", Source: SourceInferred, Applied: true}
		if len(c.confirm) > 0 {
			want.Source = SourceConfirmed
		}
		if !slices.Contains(res.Read.Chips, want) {
			t.Errorf("%+v: chips %+v, want %+v", c, res.Read.Chips, want)
		}
	}
	// Dropping the role chip lists every job by the query's order alone.
	res, err := s.Search(ctx, "alice", Query{Text: "ai engineer London", RoleTypes: &chips, Drop: []string{KindRole}})
	if err != nil {
		t.Fatal(err)
	}
	if role, other := split(res); len(other) != 0 || res.Unrelated != 0 || len(role) != 3 {
		t.Errorf("role dropped: role %v other %v unrelated %d", ids(role), ids(other), res.Unrelated)
	}
	// noRole is chips without the role reading, for the checks below.
	noRole := func(cs []Chip) []Chip {
		return slices.DeleteFunc(slices.Clone(cs), func(c Chip) bool { return c.Kind == KindRole })
	}

	res, err = s.Search(ctx, "alice", Query{Text: "ai engineer intern", RoleTypes: &chips})
	if err != nil {
		t.Fatal(err)
	}
	if role, _ := split(res); len(role) != 2 || role[0].EventID != "intern" {
		t.Errorf("ai engineer intern showed %v, want intern first of 2", ids(role))
	}
	// Internship is lit as a guess; no place is read.
	if c := noRole(res.Read.Chips); res.Read == nil || res.Read.RoleType != "internship" || res.Read.City != "" ||
		len(c) != 1 || c[0] != (Chip{Kind: KindRoleType, Value: "internship", Source: SourceInferred, Applied: true}) {
		t.Errorf("read %+v, want only an inferred internship chip", res.Read)
	}

	// A guessed place that leaves nothing is dropped and said so; "in
	// Paris" typed as a pattern, or a confirmed chip, stays a filter.
	put2 := func(j Job, city string) {
		t.Helper()
		j.Location, j.Attrs = &Location{City: city}, map[string]string{"country": "FR"}
		if err := a.Put(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	put2(Job{EventID: "paris-baker", Title: "Graduate Baker", Vector: testutil.RandUnit(6)}, "Paris")
	res, err = s.Search(ctx, "alice", Query{Text: "ai engineer paris", RoleTypes: &chips})
	if err != nil {
		t.Fatal(err)
	}
	if res.Read.City != "" || res.Read.Note != "No ai engineer roles in Paris; showing all places" || len(res.Results) == 0 {
		t.Errorf("guessed place kept: read %+v results %v", res.Read, ids(res.Results))
	}
	if c := noRole(res.Read.Chips); len(c) != 1 || c[0] != (Chip{Kind: KindCity, Value: "Paris", Source: SourceInferred}) {
		t.Errorf("chips %+v, want paris not applied", c)
	}
	for _, q := range []Query{{Text: "ai engineer in paris", RoleTypes: &chips}, {Text: "ai engineer paris", RoleTypes: &chips, Confirm: []string{KindCity}}} {
		res, err = s.Search(ctx, "alice", q)
		if err != nil {
			t.Fatal(err)
		}
		c := noRole(res.Read.Chips)
		if role, _ := split(res); res.Read.City != "Paris" || res.Read.Note != "" || len(role) != 0 || len(c) != 1 || !c[0].Applied || c[0].Source == SourceInferred {
			t.Errorf("%+v: read %+v results %v", q, res.Read, ids(res.Results))
		}
	}
	res, err = s.Search(ctx, "alice", Query{Text: "ai engineer London", RoleTypes: &chips, Drop: []string{KindCity}})
	if err != nil || res.Read.City != "" || len(noRole(res.Read.Chips)) != 0 {
		t.Errorf("dropped city: read %+v %v", res.Read, err)
	}
}

// evalRankers are the rankings the live eval compares; each orders the
// eval corpus for a query (text and its embedding).
var evalRankers = []struct {
	name string
	rank func(jobs []Job, text string, q []float64) []Job
}{
	// What Search ranks by today: the query embedding alone (no dials,
	// no rules, so only relevance is measured).
	{"vector", func(jobs []Job, _ string, q []float64) []Job {
		out := append([]Job(nil), jobs...)
		s := make(map[string]float64, len(out))
		for _, j := range out {
			s[j.EventID] = vec.Dot(j.Vector, q)
		}
		sort.SliceStable(out, func(i, k int) bool { return s[out[i].EventID] > s[out[k].EventID] })
		return out
	}},
}

// TestSearchEvalLive runs the eval on the live archive, read-only:
// SEARCH_EVAL_BUCKET, SEARCH_EVAL_EMBED (the embedder URL) and
// SEARCH_EVAL_TOKEN (an identity token for it). SEARCH_EVAL_SHOW lists
// queries whose top 10 are printed. Titles and companies only.
func TestSearchEvalLive(t *testing.T) {
	bucket := os.Getenv("SEARCH_EVAL_BUCKET")
	if bucket == "" {
		t.Skip("SEARCH_EVAL_BUCKET not set")
	}
	ctx := context.Background()
	jobs := liveJobs(t, bucket)
	qs := loadEval(t)
	texts := make([]string, len(qs))
	for i, q := range qs {
		texts[i] = q.Q
	}
	ec := &embed.Client{URL: os.Getenv("SEARCH_EVAL_EMBED"), HTTP: &http.Client{Timeout: 120 * time.Second, Transport: bearer{os.Getenv("SEARCH_EVAL_TOKEN")}}}
	vs, err := ec.Embed(ctx, texts)
	if err != nil {
		t.Fatal(err)
	}
	show := map[string]bool{}
	for _, s := range strings.Split(os.Getenv("SEARCH_EVAL_SHOW"), ",") {
		show[strings.TrimSpace(s)] = true
	}
	t.Logf("corpus: %d open jobs", len(jobs))
	rankers := append([]struct {
		name string
		rank func(jobs []Job, text string, q []float64) []Job
	}(nil), evalRankers...)
	// Search as it runs live steers the query with the dials the page
	// sends: here a fictional profile's mid weights on the curated concepts.
	if set, err := steer.LoadRadar("../../../../radars/tech.json", "../../../../radars/vectors/tech"); err == nil {
		dials := map[string]float64{"startup": 0.1, "research": 0.2, "platform": 0.3, "ml_ai": 0.3, "security": 0.1, "frontend": 0.2, "data": 0.3}
		vector := evalRankers[0].rank
		rankers = append(rankers, struct {
			name string
			rank func(jobs []Job, text string, q []float64) []Job
		}{"steered", func(jobs []Job, text string, q []float64) []Job {
			sq, _ := set.Steer(q, dials)
			return vector(jobs, text, sq)
		}})
	} else {
		t.Logf("no radar, steered ranker skipped: %v", err)
	}
	// The hybrid ranker reads each query against the archive, embeds what
	// it read (misspellings fixed, places out) and fuses lexical and vector
	// ranks.
	lx := NewLexicon(jobs)
	// SEARCH_EVAL_TITLES: a file of title vectors (made, then reused, by
	// evalTitleRows), so the hybrid ranker gates on titles' meaning as
	// Search does once the packer has embedded them.
	rows := evalTitleRows(t, lx, ec, os.Getenv("SEARCH_EVAL_TITLES"))
	rankers = append(rankers, struct {
		name string
		rank func(jobs []Job, text string, q []float64) []Job
	}{"hybrid", func(jobs []Job, text string, _ []float64) []Job {
		p := lx.Read(text)
		vs, err := ec.Embed(ctx, []string{p.Text})
		if err != nil {
			t.Fatal(err)
		}
		qv, _ := vec.Normalize(vs[0])
		var tcos []float64
		if rows != nil && p.Role != "" {
			rv, err := ec.Embed(ctx, []string{p.Role})
			if err != nil {
				t.Fatal(err)
			}
			u, _ := vec.Normalize(rv[0])
			tcos = titleCosines(rows, u)
		}
		ids, _, rel, near := lx.RetrieveNear(p, qv, tcos)
		// Search lists the role's word matches, then titles near it in
		// meaning, then what Related does not keep (the role chip is a
		// guess until confirmed).
		if rel != nil {
			var role, close, other []string
			for _, id := range ids {
				switch _, ok := rel[id]; {
				case near[id]:
					close = append(close, id)
				case ok:
					role = append(role, id)
				default:
					other = append(other, id)
				}
			}
			ids = slices.Concat(role, close, other)
		}
		if p.Shown != "" || p.Company != "" || p.Country != "" || p.City != "" || p.Mode != "" {
			t.Logf("hybrid read %q: terms %v company %q city %q country %q mode %q shown %q", text, p.Terms, p.Company, p.City, p.Country, p.Mode, p.Shown)
		}
		if show[text] {
			t.Logf("hybrid read %q: role %q", text, p.Role)
		}
		byID := make(map[string]Job, len(jobs))
		for _, j := range jobs {
			byID[j.EventID] = j
		}
		out := make([]Job, 0, len(ids))
		for _, id := range ids {
			if j, ok := byID[id]; ok {
				out = append(out, j)
			}
		}
		return out
	}})
	type agg struct{ p, n, m float64 }
	// Kinds field and unseen run as typed and again with the Graduate and
	// Junior chips on (kind+lvl), the owner's live setting.
	type evalRun struct {
		q    evalQuery
		i    int // into vs
		kind string
	}
	var runs []evalRun
	for i, q := range qs {
		runs = append(runs, evalRun{q, i, q.Kind})
		if q.Kind == "field" || q.Kind == "unseen" {
			c := q
			c.RoleTypes = []string{"graduate", "junior"}
			runs = append(runs, evalRun{c, i, q.Kind + "+lvl"})
		}
	}
	var out *os.File
	if path := os.Getenv("SEARCH_EVAL_OUT"); path != "" {
		if out, err = os.Create(path); err != nil {
			t.Fatal(err)
		}
		defer out.Close()
	}
	for _, r := range rankers {
		byKind := map[string]*agg{}
		var tot agg
		for _, run := range runs {
			q, i := run.q, run.i
			q.Kind = run.kind
			corpus := levelCorpus(jobs, q, lx)
			in := 0
			for _, j := range corpus {
				if q.relevant(j) {
					in++
				}
			}
			qv, _ := vec.Normalize(vs[i])
			ranked := r.rank(corpus, q.Q, qv)
			p, n, m := evalMetrics(q, ranked, in)
			t.Logf("%-7s %-13s P@10 %.1f nDCG %.2f MRR %.2f rel %4d  %s", r.name, q.Kind, p, n, m, in, q.Q)
			if out != nil {
				b, _ := json.Marshal(map[string]any{"ranker": r.name, "kind": q.Kind, "q": q.Q, "p10": p, "ndcg": n, "mrr": m, "rel": in})
				fmt.Fprintln(out, string(b))
			}
			if byKind[q.Kind] == nil {
				byKind[q.Kind] = &agg{}
			}
			k := byKind[q.Kind]
			k.p, k.n, k.m = k.p+p, k.n+n, k.m+m
			tot.p, tot.n, tot.m = tot.p+p, tot.n+n, tot.m+m
			if show[q.Q] {
				var lines []string
				for x := 0; x < 10 && x < len(ranked); x++ {
					mark := " "
					if q.relevant(ranked[x]) {
						mark = "+"
					}
					lines = append(lines, fmt.Sprintf("  %s %2d %s | %s", mark, x+1, strings.Join(strings.Fields(ranked[x].Title), " "), strings.Join(strings.Fields(ranked[x].Company.Name), " ")))
				}
				t.Logf("%s top 10 for %q:\n%s", r.name, q.Q, strings.Join(lines, "\n"))
				if in <= 12 {
					for _, j := range corpus {
						if q.relevant(j) {
							t.Logf("%s relevant in the corpus for %q: %s | %s", r.name, q.Q, strings.Join(strings.Fields(j.Title), " "), j.Company.Name)
						}
					}
				}
			}
		}
		kinds := make([]string, 0, len(byKind))
		for k := range byKind {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		for _, k := range kinds {
			n := 0.0
			for _, run := range runs {
				if run.kind == k {
					n++
				}
			}
			a := byKind[k]
			t.Logf("%-7s kind %-13s P@10 %.2f nDCG %.2f MRR %.2f (%d queries)", r.name, k, a.p/n, a.n/n, a.m/n, int(n))
		}
		n := float64(len(runs))
		t.Logf("%-7s ALL P@10 %.2f nDCG %.2f MRR %.2f", r.name, tot.p/n, tot.n/n, tot.m/n)
	}
}

// evalTitleRows is each lexicon job's title vector by position, read from
// path (a gob of title key to unit vector) and topped up by embedding the
// titles it lacks; nil when path is empty. 18k titles take about 5
// minutes to embed the first time.
func evalTitleRows(t *testing.T, lx *Lexicon, ec *embed.Client, path string) [][]float32 {
	t.Helper()
	if path == "" {
		return nil
	}
	m := map[string][]float64{}
	if f, err := os.Open(path); err == nil {
		if err := gob.NewDecoder(f).Decode(&m); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	var missing []string
	for _, j := range lx.jobs {
		if k := titleKey(j.Title); m[k] == nil && !slices.Contains(missing, k) {
			missing = append(missing, k)
		}
	}
	for i := 0; i < len(missing); i += 128 {
		b := missing[i:min(i+128, len(missing))]
		vs, err := ec.Embed(context.Background(), b)
		if err != nil {
			t.Fatal(err)
		}
		for n, v := range vs {
			m[b[n]], _ = vec.Normalize(v)
		}
	}
	if len(missing) > 0 {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := gob.NewEncoder(f).Encode(m); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	rows := make([][]float32, len(lx.jobs))
	for i, j := range lx.jobs {
		v := m[titleKey(j.Title)]
		rows[i] = make([]float32, len(v))
		for x, y := range v {
			rows[i][x] = float32(y)
		}
	}
	t.Logf("title vectors: %d titles, %d embedded now", len(m), len(missing))
	return rows
}

// levelCorpus is the jobs q's level chips allow (all of them without
// chips), with the level the query names allowed too, as Search does. An
// unstated job asking at most 2 essential years is entry level under the
// Graduate or Junior chip (level.go; the full-text reading is left out).
func levelCorpus(jobs []Job, q evalQuery, lx *Lexicon) []Job {
	if len(q.RoleTypes) == 0 {
		return jobs
	}
	r := &store.Rules{RoleTypes: q.RoleTypes}
	if rt := lx.Read(q.Q).RoleType; rt != "" {
		r.RoleTypes = append(slices.Clone(r.RoleTypes), rt)
	}
	var out []Job
	entry := slices.Contains(r.RoleTypes, "graduate") || slices.Contains(r.RoleTypes, "junior")
	for _, j := range jobs {
		attrs := RetagJob(j)
		why := Removed(r, attrs)
		if why == RuleRoleType && entry && attrs["role_type"] == "unstated" {
			if y := verdict.MinYears(j.Stated); y >= 0 && y <= 2 {
				why = ""
			}
		}
		if why == "" {
			out = append(out, j)
		}
	}
	return out
}

// liveJobs is the live archive's open jobs with vectors, read-only.
func liveJobs(t *testing.T, bucket string) []Job {
	t.Helper()
	ctx := context.Background()
	gc, err := storage.NewClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b := gc.Bucket(bucket)
	a := &Archive{Blob: blob.GCS{Bucket: b, Name: bucket}, Lister: GCSLister{Bucket: b}, Now: time.Now}
	all, err := a.Recent(ctx, RecentDays)
	if err != nil {
		t.Fatal(err)
	}
	var jobs []Job
	for _, j := range all {
		if j.Lifecycle != "closed" && len(j.Vector) == vec.Dim && !JunkTitle(j.Title) {
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// TestSearchFamiliesLive prints, for SEARCH_EVAL_FAMILIES (comma-separated
// words), each candidate family member with its title count and centroid
// cosine, and how each eval query is read: the numbers familyCos was set
// from. SEARCH_EVAL_BUCKET as for TestSearchEvalLive.
func TestSearchFamiliesLive(t *testing.T) {
	bucket, ws := os.Getenv("SEARCH_EVAL_BUCKET"), os.Getenv("SEARCH_EVAL_FAMILIES")
	if bucket == "" || ws == "" {
		t.Skip("SEARCH_EVAL_BUCKET or SEARCH_EVAL_FAMILIES not set")
	}
	jobs := liveJobs(t, bucket)
	lx := NewLexicon(jobs)
	for _, w := range strings.Split(ws, ",") {
		w = stem(strings.TrimSpace(w))
		cw := lx.centroid(w)
		for _, c := range lx.familyCandidates(w) {
			t.Logf("%-14s df %5d ~ %-16s df %5d cos %.3f", w, lx.df[w], c, lx.df[c], cosine(cw, lx.centroid(c)))
		}
		t.Logf("%-14s family %v", w, lx.forms(w))
	}
	for _, q := range loadEval(t) {
		p := lx.Read(q.Q)
		var dfs []string
		for i, x := range p.Terms {
			dfs = append(dfs, fmt.Sprintf("%s%v:%d", x, p.termForms(i), lx.family(x).df))
		}
		t.Logf("read %-40q role %-12q %s", q.Q, p.Role, strings.Join(dfs, " "))
	}
	// Does one company's batch skew the counts? Share of each word's titles
	// by the company with most of them.
	for _, w := range []string{"engineering", "engineer", "ai", "support", "associate"} {
		by := map[string]int{}
		n := 0
		for i, d := range lx.docs {
			if hasWord(d.title, w) {
				n++
				by[lx.jobs[i].Company.Name]++
			}
		}
		top, tn := "", 0
		for c, k := range by {
			if k > tn {
				top, tn = c, k
			}
		}
		t.Logf("df %-12s %5d, top company %s %d", w, n, top, tn)
	}
}

type bearer struct{ tok string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.tok)
	return http.DefaultTransport.RoundTrip(r)
}
