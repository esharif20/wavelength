package reqs

import (
	"fmt"
	"testing"

	"github.com/esharif20/wavelength/services/ingest/internal/clean"
)

func tags(title string, ls ...clean.Line) map[string]Requirement {
	out := map[string]Requirement{}
	for _, r := range Tag(title, ls) {
		out[r.Kind+":"+r.Value] = r
	}
	return out
}

func line(h, t string) clean.Line { return clean.Line{Heading: h, Text: t} }

func TestSeedCases(t *testing.T) {
	cases := []struct {
		name  string
		title string
		lines []clean.Line
		want  map[string]bool // kind:value -> essential
		not   []string
	}{
		{"nordic and dutch", "Customer Support Engineer",
			[]clean.Line{line("Requirements", "Fluency in a Nordic language and Dutch is required.")},
			map[string]bool{"language:nordic": true, "language:dutch": true}, nil},
		{"AI expert PhD", "AI Expert PhD", nil,
			map[string]bool{"degree:phd": true}, nil},
		{"no experience required", "Graduate Software Engineer",
			[]clean.Line{line("About you", "No experience required, we will train you.")},
			map[string]bool{"years:0": true}, nil},
		{"or equivalent experience", "Software Engineer",
			[]clean.Line{line("Requirements", "BSc in Computer Science or equivalent experience.")},
			map[string]bool{"degree:bachelor": false}, nil},
		{"preferred", "Software Engineer",
			[]clean.Line{line("Requirements", "A Master's degree in Machine Learning is preferred.")},
			map[string]bool{"degree:master": false}, nil},
		{"nice to have heading", "Data Engineer",
			[]clean.Line{line("Nice to have", "3+ years of experience with Spark.")},
			map[string]bool{"years:3": false}, nil},
		{"years essential", "Backend Engineer",
			[]clean.Line{line("What we're looking for", "At least 2 years of professional experience building APIs.")},
			map[string]bool{"years:2": true}, nil},
		{"word number range", "Analyst",
			[]clean.Line{line("Requirements", "Two to four years of relevant work experience.")},
			map[string]bool{"years:2": true}, nil},
		{"class and window", "Graduate Analyst",
			[]clean.Line{line("Requirements", "You will have graduated in 2025 or 2026 with a 2:1 degree in Mathematics or a related subject.")},
			map[string]bool{"grad_window:2025-2026": true, "degree_class:2:1": true, "degree:degree": true}, nil},
		{"right to work", "Engineer",
			[]clean.Line{line("", "You must have the right to work in the UK. We are unable to offer visa sponsorship.")},
			map[string]bool{"right_to_work:gb": true, "sponsorship:none": true}, nil},
		{"clearance", "Software Engineer",
			[]clean.Line{line("Requirements", "Candidates must be eligible for SC clearance.")},
			map[string]bool{"clearance:sc": true}, nil},
		{"nationality", "Software Engineer",
			[]clean.Line{line("Requirements", "Due to the nature of the work, applicants must be sole British nationals.")},
			map[string]bool{"nationality:british": true}, nil},
		{"degree of autonomy is not a degree", "Engineer",
			[]clean.Line{line("The role", "You will work with a high degree of autonomy across 3 years of roadmap.")},
			nil, []string{"degree:degree"}},
		{"export licence is not a visa", "Engineer",
			[]clean.Line{line("", "Any offer may be conditioned on your authorization to receive technology controlled under U.S. export laws without sponsorship for an export license.")},
			nil, []string{"sponsorship:none"}},
		{"first-class concern is not a degree class", "Engineer",
			[]clean.Line{line("The role", "Make performance a first-class engineering concern.")},
			nil, []string{"degree_class:first"}},
		{"start date is not a graduation window", "Graduate Engineer",
			[]clean.Line{line("", "Start Date: November 2026.")},
			nil, []string{"grad_window:2026"}},
		{"required degree, preferred background", "Analyst",
			[]clean.Line{line("Requirements", "Bachelor's degree required, with a technical background (e.g., engineering) highly preferred.")},
			map[string]bool{"degree:bachelor": true}, nil},
		{"lowest level wins", "Intern",
			[]clean.Line{line("Requirements", "You are enrolled in a Bachelor's, Master's, or PhD program.")},
			map[string]bool{"degree:bachelor": true}, []string{"degree:phd"}},
		{"ts/sci is not sc", "Engineer",
			[]clean.Line{line("Requirements", "Active TS/SCI security clearance.")},
			map[string]bool{"clearance:ts": true}, nil},
		{"master as a verb, BA as a job", "Business Analyst",
			[]clean.Line{line("The role", "Keep the master plan up to date and perform the normal BA duties.")},
			nil, []string{"degree:master", "degree:bachelor"}},
		{"graduate recruiter is not a window", "Trainee",
			[]clean.Line{line("", "Most Popular Graduate Recruiter in Law 2024.")},
			nil, []string{"grad_window:2024"}},
		{"national cyber centre is not a nationality", "Engineer",
			[]clean.Line{line("Requirements", "Knowledge of UK National Cyber Security Centre guidance.")},
			nil, []string{"nationality:british"}},
		{"programming language is not a language", "Engineer",
			[]clean.Line{line("Requirements", "Fluent in Go and Python.")},
			nil, []string{"language:go"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := tags(c.title, c.lines...)
			for k, ess := range c.want {
				r, ok := got[k]
				if !ok {
					t.Fatalf("missing %s; got %v", k, got)
				}
				if r.Essential != ess {
					t.Errorf("%s essential=%v, want %v (%q)", k, r.Essential, ess, r.Quote)
				}
				if r.Quote == "" && c.title == "" {
					t.Errorf("%s has no quote", k)
				}
			}
			for _, k := range c.not {
				if _, ok := got[k]; ok {
					t.Errorf("unexpected %s in %v", k, got)
				}
			}
		})
	}
}

func TestQuoteIsTheSentence(t *testing.T) {
	rs := Tag("Engineer", []clean.Line{line("Requirements", "You love tests. You have 3 years of experience in Go. You like tea.")})
	if len(rs) != 1 || rs[0].Quote != "You have 3 years of experience in Go." {
		t.Fatalf("got %+v", rs)
	}
}

func TestSubject(t *testing.T) {
	rs := Tag("Engineer", []clean.Line{line("Requirements", "A degree in Computer Science, Engineering or a related field.")})
	if len(rs) != 1 || rs[0].Subject == "" {
		t.Fatalf("got %s", fmt.Sprint(rs))
	}
}
