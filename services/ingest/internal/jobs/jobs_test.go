package jobs

import "testing"

func TestEventIDStableAcrossEdits(t *testing.T) {
	p := Posting{ATS: &ATS{Type: "greenhouse", Slug: "monzo", JobID: "123"}, Title: "Backend Engineer"}
	k := CanonicalKey(p)
	if k != "greenhouse:monzo:123" {
		t.Fatalf("key %q", k)
	}
	p.Title = "Backend Engineer (Payments)"
	if CanonicalKey(p) != k {
		t.Fatal("key changed with title")
	}
	// sha256("job:greenhouse:monzo:123")[:16], computed with shasum.
	if got := EventID(k); got != "02928fc03f3a6d17" {
		t.Fatalf("event id %q", got)
	}
}

func TestSimHashNearForSameJob(t *testing.T) {
	a := SimHash("Monzo", "Backend Engineer, Payments", "London")
	b := SimHash("Monzo Ltd", "Backend Engineer - Payments", "London")
	c := SimHash("Deliveroo", "Data Scientist", "London")
	if !Near(a, b) {
		t.Fatalf("same job not near: %064b", a^b)
	}
	if Near(a, c) {
		t.Fatal("different jobs near")
	}
}

func TestBandsShareOneWhenNear(t *testing.T) {
	a := uint64(0xdeadbeefcafef00d)
	b := a ^ (1 << 3) ^ (1 << 20) ^ (1 << 40)
	shared := 0
	ba, bb := Bands(a), Bands(b)
	for i := range ba {
		if ba[i] == bb[i] {
			shared++
		}
	}
	if shared != 1 {
		t.Fatalf("shared %d bands, want 1", shared)
	}
}

func TestCanonicalKeyWithoutATS(t *testing.T) {
	p := Posting{Company: Company{Name: "Acme"}, Title: "SRE", Location: ParseLocation("London, UK")}
	if k := CanonicalKey(p); len(k) != len("simhash:")+16 {
		t.Fatalf("key %q", k)
	}
}

func TestParseLocation(t *testing.T) {
	cases := []struct{ raw, country, city string }{
		{"London, UK", "GB", "London"},
		{"Lisbon, Portugal", "PT", "Lisbon"},
		{"Long Beach, CA", "US", "Long Beach"},
		{"Remote - UK", "GB", ""},
		{"Manchester", "GB", "Manchester"},
		{"Somewhere", "", "Somewhere"},
		{"", "", ""},
	}
	for _, c := range cases {
		l := ParseLocation(c.raw)
		if deref(l.Country) != c.country || deref(l.City) != c.city {
			t.Errorf("%q: got %q %q, want %q %q", c.raw, deref(l.Country), deref(l.City), c.country, c.city)
		}
	}
}

func TestSeniority(t *testing.T) {
	cases := map[string]string{
		"Software Engineering Intern":    "intern",
		"Graduate Software Engineer":     "grad",
		"Senior Graduate Recruiter":      "senior",
		"Junior Backend Developer":       "junior",
		"Software Engineer II":           "mid",
		"Staff Engineer, Platform":       "senior",
		"Software Engineer":              "unknown",
		"Engineering Manager, Payments":  "senior",
		"2027 Summer Analyst Internship": "intern",
	}
	for title, want := range cases {
		if got := Seniority("", title); got != want {
			t.Errorf("%q: %s, want %s", title, got, want)
		}
	}
	if got := Seniority("Entry level", "Engineer"); got != "grad" {
		t.Errorf("hint: %s", got)
	}
}

func TestRemoteAndSponsor(t *testing.T) {
	if Remote("Hybrid, 2 days a week in the office") != "hybrid" || Remote("Fully remote within the UK") != "remote" || Remote("We like cats") != "unknown" {
		t.Fatal("remote")
	}
	if s := SponsorFromText("We are unable to offer visa sponsorship for this role."); s == nil || *s {
		t.Fatal("no sponsor")
	}
	if s := SponsorFromText("Visa sponsorship is available."); s == nil || !*s {
		t.Fatal("sponsor")
	}
	if SponsorFromText("Great team") != nil {
		t.Fatal("unknown")
	}
}
