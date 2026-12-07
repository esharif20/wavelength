package search

import (
	"slices"
	"strings"
)

// A role family is the kind of work a title names, read from its qualifier words and head noun: a data engineer,
// a data analyst and a data scientist are three families, frontend and backend are two, and a developer for a
// platform such as ServiceNow or Salesforce is not devops. The role gate (relatedNear) reads the query's role phrase
// the same way: a title of another family is never the role, however near its vector or its title's meaning
// (search-health-1206: Data Engineer listed for "data analyst" by title meaning, ServiceNow Developer for "frontend
// developer" by vector rank). Families are curated, not learned, so the gate is the same on every archive.

// roleFamilySeed lists each family's word runs, written as typed; roleFamilyRuns tokenises them as titles are.
// Runs that share a family are synonyms for the gate: SRE, platform and infrastructure engineers are one family.
var roleFamilySeed = []struct {
	name string
	runs []string
}{
	{"frontend", []string{"frontend", "front end", "react", "angular", "vue", "ui engineer", "ui developer", "web developer", "web engineer"}},
	{"backend", []string{"backend", "back end", "server side"}},
	{"fullstack", []string{"fullstack", "full stack"}},
	{"ios", []string{"ios", "swift"}},
	{"android", []string{"android"}},
	{"mobile", []string{"mobile", "reactnative", "flutter"}},
	{"devops", []string{"devops", "dev ops", "sre", "site reliability", "platform engineer", "infrastructure", "cloud engineer", "production engineer"}},
	{"ml", []string{"ai", "ml", "machine learning", "artificial intelligence", "llm", "genai", "gen ai", "generative ai", "deep learning", "mlops", "nlp"}},
	{"embedded", []string{"embedded", "firmware", "bsp", "rtos", "microcontroller"}},
	{"electrical", []string{"electrical", "eica", "instrumentation"}},
	{"security", []string{"security", "cybersecurity", "cyber", "infosec", "appsec", "penetration", "pentest"}},
	{"quant", []string{"quant", "quantitative"}},
	{"qa", []string{"qa", "sdet", "quality assurance", "test", "testing", "tester"}},
	{"network", []string{"network", "networking"}},
	{"analytics-eng", []string{"analytics engineer"}},
	{"data-science", []string{"data science"}},
	{"platform-dev", []string{"servicenow", "salesforce", "sap", "abap", "dynamics 365", "pega", "outsystems", "mendix", "sharepoint", "power platform", "power apps", "guidewire"}},
	{"support", []string{"support", "helpdesk", "help desk", "service desk"}},
}

// exclusiveFamily names families that replace every other one a title holds: a Cloud Support Associate is support,
// not cloud (devops).
var exclusiveFamily = map[string]bool{"support": true}

// familyCompat pairs families that answer for each other: a mobile engineer is an iOS and an Android one.
var familyCompat = map[[2]string]bool{{"mobile", "ios"}: true, {"mobile", "android"}: true}

// engHeaded families name engineering roles: a title of one with a manager or analyst head is not the role, even for
// a query that names no head ("devops": a DevOps Recruiter).
var engHeaded = map[string]bool{"frontend": true, "backend": true, "fullstack": true, "ios": true, "android": true, "mobile": true,
	"devops": true, "ml": true, "embedded": true, "data-eng": true, "analytics-eng": true}

// dataWords qualify a head noun into a data family: "data" + engineer is data-eng, + analyst data-analyst, +
// scientist data-science.
var dataWords = [][]string{{"data"}, {"bi"}, {"business", "intelligence"}, {"big", "data"}}

var dataHead = map[string]string{"eng": "data-eng", "analyst": "data-analyst", "scientist": "data-science"}

type familyRuns struct {
	name string
	runs [][]string
}

var roleFamilyRuns = func() []familyRuns {
	out := make([]familyRuns, len(roleFamilySeed))
	for i, f := range roleFamilySeed {
		out[i].name = f.name
		for _, r := range f.runs {
			out[i].runs = append(out[i].runs, tokens(r))
		}
	}
	return out
}()

// titleFamilies is the families title (as tokens() makes it) names, each with the title words that named it; nil when
// it names none.
func titleFamilies(title []string) map[string]string {
	// "React Native" is mobile, not React (frontend).
	ws := make([]string, 0, len(title))
	for i := 0; i < len(title); i++ {
		if title[i] == "react" && i+1 < len(title) && title[i+1] == "native" {
			ws = append(ws, "reactnative")
			i++
			continue
		}
		ws = append(ws, title[i])
	}
	var out map[string]string
	put := func(name, words string) {
		if out == nil {
			out = map[string]string{}
		}
		if _, ok := out[name]; !ok {
			out[name] = words
		}
	}
	for _, f := range roleFamilyRuns {
		for _, r := range f.runs {
			if indexRun(ws, r) >= 0 {
				put(f.name, strings.Join(r, " "))
				break
			}
		}
	}
	for _, d := range dataWords {
		if indexRun(ws, d) < 0 {
			continue
		}
		for _, w := range ws {
			if fam, ok := dataHead[headFamily[w]]; ok {
				put(fam, strings.Join(d, " ")+" "+w)
			}
		}
	}
	for name, words := range out {
		if exclusiveFamily[name] {
			return map[string]string{name: words}
		}
	}
	return out
}

// sameFamily reports whether a title of families tf can be a role of families qf.
func sameFamily(qf, tf map[string]string) bool {
	for q := range qf {
		for t := range tf {
			if q == t || familyCompat[[2]string{q, t}] || familyCompat[[2]string{t, q}] {
				return true
			}
		}
	}
	return false
}

// holdsHeadOf reports whether title has a head noun of the headFamily group fam; any title does when fam is empty.
func holdsHeadOf(title []string, fam string) bool {
	if fam == "" {
		return true
	}
	for _, w := range title {
		if headFamily[w] == fam {
			return true
		}
	}
	return false
}

// queryHeadFamily is the headFamily group of the query's head, or "eng" for a query of an engineering family that
// names no head ("devops", "full stack").
func queryHeadFamily(head []string, qf map[string]string) string {
	for _, f := range head {
		if g, ok := headFamily[f]; ok {
			return g
		}
	}
	for name := range qf {
		if engHeaded[name] {
			return "eng"
		}
	}
	return ""
}

// familyWords is the title words that named its families in qf, for the matched words the page shows.
func familyWords(qf, tf map[string]string) []string {
	var out []string
	for t, w := range tf {
		if _, ok := qf[t]; ok && !slices.Contains(out, w) {
			out = append(out, w)
		}
	}
	slices.Sort(out)
	return out
}
