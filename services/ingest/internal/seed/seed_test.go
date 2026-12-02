package seed

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestNormalizeAndID(t *testing.T) {
	cases := map[string]string{
		"Monzo Bank Ltd":             "monzo-bank",
		"Wise Payments Ltd.":         "wise-payments",
		"Acme & Sons Group PLC":      "acme-and-sons",
		"Stripe Payments UK Limited": "stripe-payments",
		"  GoCardless  ":             "gocardless",
		"UK Power":                   "uk-power",
		"Group":                      "group",
		"!!!":                        "",
	}
	for in, want := range cases {
		if got := CompanyID(in); got != want {
			t.Errorf("CompanyID(%q) = %q, want %q", in, got, want)
		}
	}
	if NormalizeName("Wise Payments Ltd.") != "wise payments" {
		t.Error("NormalizeName")
	}
}

func TestParseSponsors(t *testing.T) {
	f, err := os.Open("testdata/sponsors.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reg, err := ParseSponsors(f)
	if err != nil {
		t.Fatal(err)
	}
	// Seasonal and Creative routes are excluded, duplicates collapse.
	if reg.Len() != 7 {
		t.Errorf("Len = %d, want 7", reg.Len())
	}
	for _, n := range []string{"Monzo Bank", "monzo bank limited", "Wise Payments", "Acme and Sons", "Graphcore", "Deliveroo"} {
		if !reg.Has(n) {
			t.Errorf("want %q on register", n)
		}
	}
	for _, n := range []string{"Farm Hands", "Circus Acts", "Stripe", "Wise"} {
		if reg.Has(n) {
			t.Errorf("%q should not match", n)
		}
	}
	var nilReg *Register
	if nilReg.Has("x") || nilReg.Len() != 0 {
		t.Error("nil register")
	}
}

func TestParseSponsorsReorderedBOM(t *testing.T) {
	in := "\ufeff\"Route\",\"Organisation Name\"\n\"Skilled Worker\",\"Foo Ltd\"\n\"Skilled Worker\"\n"
	reg, err := ParseSponsors(strings.NewReader(in))
	if err != nil || !reg.Has("foo") || reg.Len() != 1 {
		t.Fatalf("reg=%v err=%v", reg, err)
	}
	if _, err := ParseSponsors(strings.NewReader("a,b\n1,2\n")); err == nil {
		t.Error("want error for missing columns")
	}
	if _, err := ParseSponsors(strings.NewReader("")); err == nil {
		t.Error("want error for empty file")
	}
}

func TestParseSlugs(t *testing.T) {
	wrapped := `{"companies":[{"name":"Monzo","domain":"monzo.com","ats":{"type":"greenhouse","slug":"monzo"},"stage":"scaleup"},{"name":" "}]}`
	got, err := ParseSlugs(strings.NewReader(wrapped))
	if err != nil || len(got) != 1 {
		t.Fatalf("got %v err %v", got, err)
	}
	if got[0].ATS != (ATS{"greenhouse", "monzo"}) || !reflect.DeepEqual(got[0].Tags, []string{"tech"}) {
		t.Errorf("%+v", got[0])
	}
	bare, err := ParseSlugs(strings.NewReader(`[{"name":"X","tags":["fintech"]}]`))
	if err != nil || len(bare) != 1 || bare[0].Tags[0] != "fintech" {
		t.Errorf("%v %v", bare, err)
	}
	if _, err := ParseSlugs(strings.NewReader("{")); err == nil {
		t.Error("want error")
	}
	f, err := os.Open("../../../../seed/tech-companies.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	real, err := ParseSlugs(f)
	if err != nil || len(real) < 50 {
		t.Fatalf("committed seed list: %d err %v", len(real), err)
	}
	ids := map[string]bool{}
	for _, c := range real {
		id := CompanyID(c.Name)
		if ids[id] || c.ATS.Slug == "" {
			t.Errorf("duplicate id or empty slug: %+v", c)
		}
		ids[id] = true
	}
}

func TestParseWorkable(t *testing.T) {
	f, err := os.Open("testdata/workable.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := ParseWorkable(f, "GB")
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ name, slug, domain string }
	var rows []row
	for _, c := range got {
		rows = append(rows, row{c.Name, c.ATS.Slug, c.Domain})
	}
	want := []row{
		{"Hugging Face", "huggingface", "huggingface.co"},
		{"Shortcode Co", "", ""},
		{"Subdomain Ltd", "subdomain", ""},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("got %v want %v", rows, want)
	}
	f.Seek(0, 0)
	all, _ := ParseWorkable(f, "")
	if len(all) != 4 {
		t.Errorf("no filter: %d", len(all))
	}
	if _, err := ParseWorkable(strings.NewReader("<jobs><job>"), "GB"); err == nil {
		t.Error("want error on truncated xml")
	}
}

type fakeWriter map[string]Company

func (f fakeWriter) Put(_ context.Context, id string, c Company) error { f[id] = c; return nil }

func TestRun(t *testing.T) {
	reg, _ := ParseSponsors(strings.NewReader("Organisation Name,Route\nGraphcore Limited,Skilled Worker\nMonzo Bank Ltd,Skilled Worker\n"))
	curated := []Company{
		{Name: "Graphcore", ATS: ATS{"greenhouse", "graphcore"}, Tags: []string{"tech"}},
		{Name: "Monzo", LegalName: "Monzo Bank Ltd", ATS: ATS{"greenhouse", "monzo"}},
		{Name: "Hugging Face"},
	}
	workable := []Company{
		{Name: "Hugging Face", Domain: "huggingface.co", ATS: ATS{"workable", "huggingface"}, Tags: []string{"tech", "ml"}},
		{Name: "Graphcore Ltd", ATS: ATS{"workable", "gc"}},
	}
	merged := Merge(curated, workable)
	if len(merged) != 3 {
		t.Fatalf("merged %d", len(merged))
	}
	if merged["graphcore"].ATS.Slug != "graphcore" {
		t.Error("first entry should win")
	}
	if hf := merged["hugging-face"]; hf.ATS.Slug != "huggingface" || hf.Domain != "huggingface.co" || len(hf.Tags) != 2 {
		t.Errorf("fill missing: %+v", hf)
	}
	w := fakeWriter{}
	st, err := Run(context.Background(), w, merged, reg)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for id := range w {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if !reflect.DeepEqual(ids, []string{"graphcore", "hugging-face", "monzo"}) {
		t.Errorf("ids %v", ids)
	}
	if !isTrue(w["graphcore"].Sponsor) || !isTrue(w["monzo"].Sponsor) || w["hugging-face"].Sponsor != nil {
		t.Errorf("sponsor flags wrong: %+v", w)
	}
	if st != (Stats{3, 2}) {
		t.Errorf("stats %+v", st)
	}
	if !reflect.DeepEqual(w["monzo"].Tags, []string{"tech"}) {
		t.Errorf("default tag: %v", w["monzo"].Tags)
	}
}

func isTrue(b *bool) bool { return b != nil && *b }

// Brand names on the boards against legal names on the register: a match
// is true, a miss is null, and nothing is ever false.
func TestSponsorBrandVsLegalName(t *testing.T) {
	f, err := os.Open("testdata/sponsors.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	reg, err := ParseSponsors(f)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]*bool{
		"Monzo":          ptr(true), // Monzo Bank Ltd
		"Monzo Bank":     ptr(true),
		"monzo bank ltd": ptr(true),
		"Snyk":           ptr(true), // Snyk UK Ltd
		"Deliveroo":      ptr(true),
		"Acme & Sons":    ptr(true), // Acme & Sons Group PLC
		"Wise":           nil,       // Wise Payments Ltd: brand differs, so unknown
		"Stripe":         nil,       // Stripe Payments UK Limited
		"Farm Hands":     nil,       // Seasonal Worker route only
		"Nobody":         nil,
	}
	companies := map[string]Company{}
	for name := range cases {
		companies[CompanyID(name)] = Company{Name: name}
	}
	w := fakeWriter{}
	if _, err := Run(context.Background(), w, companies, reg); err != nil {
		t.Fatal(err)
	}
	for name, want := range cases {
		got := w[CompanyID(name)].Sponsor
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%q: got %v want %v", name, fmtB(got), fmtB(want))
		}
	}
	// Ids are unchanged by the wider sponsor suffix list.
	if CompanyID("Monzo Bank Ltd") != "monzo-bank" {
		t.Error("CompanyID changed")
	}
}

func ptr(b bool) *bool { return &b }

func fmtB(b *bool) string {
	if b == nil {
		return "null"
	}
	return fmt.Sprint(*b)
}
