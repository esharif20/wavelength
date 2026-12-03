package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Model reads a mail the rules could not settle. The only implementation
// is Gemini on Vertex AI in the EU multi-region; tests pass a fake.
type Model interface {
	// Read returns the model's raw answer and the call's billed tokens.
	Read(ctx context.Context, m Mail) (Answer, Usage, error)
	// Name is the model id, for pricing.
	Name() string
}

// Usage is a call's billed tokens (thinking bills as output).
type Usage struct{ In, Out int }

// Answer is the model's structured output, before Validate.
type Answer struct {
	Label            string `json:"label"`
	Company          string `json:"company"`
	Role             string `json:"role"`
	Platform         string `json:"platform"`
	Sentence         string `json:"sentence"`
	Deadline         string `json:"deadline"`
	DeadlineSentence string `json:"deadline_sentence"`
	EventStart       string `json:"event_start"`
	// EventStartSentence quotes where the mail states the interview time.
	EventStartSentence string `json:"event_start_sentence"`
	Link               string `json:"link"`
	Confidence         string `json:"confidence"`
}

// schema is Vertex's responseSchema (OpenAPI subset) for Answer.
var schema = map[string]any{
	"type": "OBJECT",
	"properties": map[string]any{
		"label":                map[string]any{"type": "STRING", "enum": Labels},
		"company":              map[string]any{"type": "STRING"},
		"role":                 map[string]any{"type": "STRING"},
		"platform":             map[string]any{"type": "STRING"},
		"sentence":             map[string]any{"type": "STRING"},
		"deadline":             map[string]any{"type": "STRING"},
		"deadline_sentence":    map[string]any{"type": "STRING"},
		"event_start":          map[string]any{"type": "STRING"},
		"event_start_sentence": map[string]any{"type": "STRING"},
		"link":                 map[string]any{"type": "STRING"},
		"confidence":           map[string]any{"type": "STRING", "enum": []string{"high", "low"}},
	},
	"required": []string{"label", "company", "sentence", "confidence"},
}

// system is the instruction. Label definitions follow
// JustAJobApp/jobseeker-analytics' prompt (MIT), mapped to our states.
const system = `You classify one email a job seeker received about a job application. Answer only with the JSON schema given.
label:
- applied: the company confirms it received an application.
- assessment: the candidate is asked to take a test: online assessment, coding challenge, video interview recorded alone (HireVue), game-based or psychometric test.
- interview: the candidate is invited to a live interview, phone screen or assessment centre, or asked for availability for one.
- offer: the company offers the job.
- rejected: the company will not progress the application, or the role is closed or frozen.
- ignore: anything else (newsletters, job alerts, marketing, receipts for a finished test, mail not about the candidate's own application).
company: the hiring company, not the platform or applicant tracking system that sent the mail. Empty if not stated.
role: the job title if stated, else empty.
platform: the assessment platform if any (HackerRank, Codility, CodeSignal, HireVue, Pymetrics, TestGorilla, Mettl), else empty.
sentence: copy, word for word, the one sentence from the email that shows the label.
deadline: when the assessment or reply is due, as an ISO 8601 date-time, resolved against the email date; empty if the email states none. Never guess.
deadline_sentence: copy, word for word, the sentence that states the deadline; empty if none.
event_start: an interview's start, ISO 8601 London time, only if the email states a fixed date and time; else empty.
event_start_sentence: copy, word for word, the sentence that states that date and time; empty if none.
link: the URL to take the assessment or book the interview, copied exactly from the email; else empty.
confidence: high only if the email states the label plainly; else low.`

// Vertex is Gemini on Vertex AI. HTTP must carry Google credentials (ADC).
type Vertex struct {
	HTTP     *http.Client
	Project  string
	Location string // "eu"
	Model    string
	// MaxOutput caps output tokens (thinking included), so it caps cost.
	MaxOutput int
}

func (v *Vertex) Name() string { return v.Model }

func (v *Vertex) endpoint() string {
	// The EU multi-region is served from a regional endpoint
	// (aiplatform.eu.rep.googleapis.com), as google-genai builds it.
	return fmt.Sprintf("https://aiplatform.%s.rep.googleapis.com/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
		v.Location, url.PathEscape(v.Project), v.Location, url.PathEscape(v.Model))
}

// Prompt is the user turn the model sees; also what the worst-case cost is
// measured on.
func Prompt(m Mail) string {
	return "From: " + m.From + "\nSubject: " + m.Subject + "\nDate: " + m.Date.UTC().Format(time.RFC3339) + "\n\n" + m.Text
}

// Location is the only Vertex location mail may go to: the EU
// multi-region.
const Location = "eu"

func (v *Vertex) Read(ctx context.Context, m Mail) (Answer, Usage, error) {
	if v.Location != Location {
		return Answer{}, Usage{}, fmt.Errorf("vertex: location %q refused; mail goes only to %q", v.Location, Location)
	}
	body, _ := json.Marshal(map[string]any{
		"contents":          []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": Prompt(m)}}}},
		"systemInstruction": map[string]any{"parts": []any{map[string]any{"text": system}}},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json", "responseSchema": schema, "temperature": 0,
			"maxOutputTokens": v.MaxOutput, "thinkingConfig": map[string]any{"thinkingLevel": "LOW"},
		},
	})
	req, err := http.NewRequestWithContext(ctx, "POST", v.endpoint(), bytes.NewReader(body))
	if err != nil {
		return Answer{}, Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := v.HTTP.Do(req)
	if err != nil {
		// The URL holds no mail; the error type is enough.
		return Answer{}, Usage{}, fmt.Errorf("vertex call failed: %T", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 {
		// Status only: an error body can quote the prompt.
		return Answer{}, Usage{}, fmt.Errorf("vertex: HTTP %d", res.StatusCode)
	}
	var out struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		UsageMetadata struct {
			Prompt   int `json:"promptTokenCount"`
			Output   int `json:"candidatesTokenCount"`
			Thoughts int `json:"thoughtsTokenCount"`
		} `json:"usageMetadata"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Candidates) == 0 || len(out.Candidates[0].Content.Parts) == 0 {
		return Answer{}, Usage{}, errors.New("vertex: no candidate")
	}
	u := Usage{In: out.UsageMetadata.Prompt, Out: out.UsageMetadata.Output + out.UsageMetadata.Thoughts}
	var a Answer
	if err := json.Unmarshal([]byte(out.Candidates[0].Content.Parts[0].Text), &a); err != nil {
		return Answer{}, u, errors.New("vertex: answer is not JSON")
	}
	return a, u, nil
}

// Prices are Vertex micro-USD per token (= USD per 1M tokens), eu rates,
// the same table as services/tailor/llm.py (read 2026-12-03). An unpriced
// model is refused, so it cannot run against the monthly ceiling unmeasured.
var Prices = map[string][2]float64{
	"gemini-3.1-flash-lite": {0.275, 1.65},
	"gemini-3.5-flash-lite": {0.33, 2.75},
	"gemini-3.5-flash":      {1.65, 9.90},
}

// Cost is a call's price in micro-USD, rounded up; ok false when unpriced.
func Cost(model string, in, out int) (int64, bool) {
	p, ok := Prices[model]
	if !ok {
		return 0, false
	}
	return int64(math.Ceil(float64(in)*p[0] + float64(out)*p[1])), true
}

// WorstCase bounds a call's cost before it is made: a token is at least one
// byte, so prompt + system + schema bytes bound the input; MaxOutput bounds
// the output.
func WorstCase(model string, m Mail, maxOut int) (int64, bool) {
	sch, _ := json.Marshal(schema)
	return Cost(model, len(Prompt(m))+len(system)+len(sch), maxOut)
}

// Validate turns the model's answer into a Verdict, or ok false when it is
// unusable. The label and confidence must be in their enums; quoted
// sentences and links must appear in the mail itself, so nothing invented
// is shown or stored; a deadline needs a sentence that states it.
func Validate(a Answer, m Mail) (v Verdict, deadline, eventStart *time.Time, deadlineSentence, link string, ok bool) {
	label := strings.ToLower(strings.TrimSpace(a.Label))
	conf := strings.ToLower(strings.TrimSpace(a.Confidence))
	if !ValidLabel(label) || (conf != "high" && conf != "low") {
		return Verdict{}, nil, nil, "", "", false
	}
	text := strings.Join(strings.Fields(m.Subject+" "+m.Text), " ")
	quoted := func(s string) bool {
		s = strings.Join(strings.Fields(s), " ")
		return s != "" && strings.Contains(text, s)
	}
	v = Verdict{Label: label, Company: short(a.Company, 80), Role: short(a.Role, 120), Platform: short(a.Platform, 40), By: "model", Confidence: conf}
	if quoted(a.Sentence) {
		v.Sentence = clip(strings.Join(strings.Fields(a.Sentence), " "))
	} else {
		// An unquoted sentence may be made up: show the subject instead and
		// let the owner confirm.
		v.Sentence, v.Confidence = clip(strings.Join(strings.Fields(m.Subject), " ")), "low"
	}
	// A deadline is read again from the sentence the model quoted, by the
	// same rules that read the mail: the model's own date is never used.
	if a.Deadline != "" && quoted(a.DeadlineSentence) {
		if t, sent, ok := Deadline(a.DeadlineSentence, m.Date); ok {
			deadline, deadlineSentence = &t, sent
		}
	}
	// An interview time needs a quoted sentence stating that date and
	// time; otherwise the proposal has no time.
	if a.EventStart != "" && quoted(a.EventStartSentence) {
		if t, err := parseWhen(a.EventStart); err == nil && StatesTime(a.EventStartSentence, m.Date, t) {
			eventStart = &t
		}
	}
	if l := strings.TrimSpace(a.Link); strings.HasPrefix(l, "https://") && strings.Contains(m.Text, l) {
		link = l
	}
	return v, deadline, eventStart, deadlineSentence, link, true
}

func parseWhen(s string) (time.Time, error) {
	for _, f := range []string{time.RFC3339, "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(f, strings.TrimSpace(s), london); err == nil {
			if f == "2006-01-02" {
				t = t.Add(23*time.Hour + 59*time.Minute)
			}
			return t.UTC(), nil
		}
	}
	return time.Time{}, errors.New("bad time")
}

func short(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
