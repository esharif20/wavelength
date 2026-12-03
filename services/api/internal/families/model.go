package families

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Ask is everything the model sees about one family: ad text only (titles,
// the skills the ads name with their counts, requirement sentences quoted
// from the ads). No CV, no owner, no profile.
type Ask struct {
	Family string
	Titles []string
	Skills []AskSkill
	Quotes []string
}

// AskSkill is one skill with how many of the family's ads name it this
// week and before it.
type AskSkill struct {
	Skill            string
	Jobs, Week, Prev int
}

// Picks is the model's answer before it is checked.
type Picks struct {
	Must   []string `json:"must"`
	Rising []string `json:"rising"`
}

// Usage is a call's billed tokens (thinking bills as output).
type Usage struct{ In, Out int }

// Location is the only Vertex location: the EU multi-region, as mail.
const Location = "eu"

// Model picks a family's must-have and rising skills.
type Model interface {
	Pick(ctx context.Context, a Ask) (Picks, Usage, error)
	Name() string
}

var schema = map[string]any{
	"type": "OBJECT",
	"properties": map[string]any{
		"must":   map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
		"rising": map[string]any{"type": "ARRAY", "items": map[string]any{"type": "STRING"}},
	},
	"required": []string{"must", "rising"},
}

const system = `You read the job ads of one role family. Answer only with the JSON schema given.
must: the 6 to 10 skills a candidate for this family must have, most important first. Choose only from the skills listed, written exactly as listed. Prefer skills many ads name; leave out skills that are generic for all office work or that only a few ads name.
rising: up to 3 skills from the list whose share of ads grew this week against the earlier weeks, written exactly as listed. Leave it empty if none grew.`

// Prompt is the user turn, and what the worst-case cost is measured on.
func Prompt(a Ask) string {
	var b strings.Builder
	b.WriteString("Role family: " + a.Family + "\n\nSample titles:\n")
	for _, t := range a.Titles {
		b.WriteString("- " + t + "\n")
	}
	b.WriteString("\nSkills named by the ads (skill: ads in total, ads this week, ads in the earlier weeks):\n")
	for _, s := range a.Skills {
		b.WriteString("- " + s.Skill + ": " + strconv.Itoa(s.Jobs) + ", " + strconv.Itoa(s.Week) + ", " + strconv.Itoa(s.Prev) + "\n")
	}
	if len(a.Quotes) > 0 {
		b.WriteString("\nRequirements quoted from the ads:\n")
		for _, q := range a.Quotes {
			b.WriteString("- " + q + "\n")
		}
	}
	return b.String()
}

// worstTokens bounds a call's input tokens before it is made (a token is at
// least a byte), as mail.WorstCase does.
func worstTokens(a Ask) int {
	sch, _ := json.Marshal(schema)
	return len(Prompt(a)) + len(system) + len(sch)
}

// Vertex is Gemini on Vertex AI in the EU multi-region, as mail's.
type Vertex struct {
	HTTP      *http.Client
	Project   string
	Model     string
	MaxOutput int
}

func (v *Vertex) Name() string { return v.Model }

func (v *Vertex) Pick(ctx context.Context, a Ask) (Picks, Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"contents":          []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": Prompt(a)}}}},
		"systemInstruction": map[string]any{"parts": []any{map[string]any{"text": system}}},
		"generationConfig": map[string]any{
			"responseMimeType": "application/json", "responseSchema": schema, "temperature": 0,
			"maxOutputTokens": v.MaxOutput, "thinkingConfig": map[string]any{"thinkingLevel": "LOW"},
		},
	})
	u := fmt.Sprintf("https://aiplatform.%s.rep.googleapis.com/v1/projects/%s/locations/%s/publishers/google/models/%s:generateContent",
		Location, url.PathEscape(v.Project), Location, url.PathEscape(v.Model))
	req, err := http.NewRequestWithContext(ctx, "POST", u, bytes.NewReader(body))
	if err != nil {
		return Picks{}, Usage{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := v.HTTP.Do(req)
	if err != nil {
		return Picks{}, Usage{}, fmt.Errorf("vertex call failed: %T", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != 200 {
		return Picks{}, Usage{}, fmt.Errorf("vertex: HTTP %d", res.StatusCode)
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
		return Picks{}, Usage{}, errors.New("vertex: no candidate")
	}
	use := Usage{In: out.UsageMetadata.Prompt, Out: out.UsageMetadata.Output + out.UsageMetadata.Thoughts}
	var p Picks
	if err := json.Unmarshal([]byte(out.Candidates[0].Content.Parts[0].Text), &p); err != nil {
		return Picks{}, use, errors.New("vertex: answer is not JSON")
	}
	return p, use, nil
}
