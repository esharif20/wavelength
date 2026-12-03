package mail

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVertexCallsTheEUEndpointWithTheSchemaAndReadsUsage(t *testing.T) {
	var got map[string]any
	var url string
	status := 200
	hc := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		url = r.URL.String()
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		body := `{"candidates":[{"content":{"parts":[{"text":"{\"label\":\"interview\",\"company\":\"Wonka\",\"sentence\":\"s\",\"confidence\":\"high\"}"}]}}],"usageMetadata":{"promptTokenCount":800,"candidatesTokenCount":60,"thoughtsTokenCount":40}}`
		if status != 200 {
			body = `{"error":{"message":"echo SECRET-BODY"}}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})}
	v := &Vertex{HTTP: hc, Project: "p1", Location: "eu", Model: "gemini-3.1-flash-lite", MaxOutput: 1024}
	m := Mail{From: "a@b.com", Subject: "s", Date: time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC), Text: "SECRET-BODY"}
	a, u, err := v.Read(context.Background(), m)
	if err != nil || a.Label != "interview" || u.In != 800 || u.Out != 100 {
		t.Fatalf("%+v %+v %v", a, u, err)
	}
	if url != "https://aiplatform.eu.rep.googleapis.com/v1/projects/p1/locations/eu/publishers/google/models/gemini-3.1-flash-lite:generateContent" {
		t.Errorf("url %s", url)
	}
	gc := got["generationConfig"].(map[string]any)
	if gc["responseMimeType"] != "application/json" || gc["responseSchema"] == nil || gc["maxOutputTokens"].(float64) != 1024 {
		t.Errorf("config %+v", gc)
	}
	status = 400
	if _, _, err := v.Read(context.Background(), m); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Errorf("error %v", err)
	}
	if c, ok := Cost("gemini-3.1-flash-lite", 1_000_000, 0); !ok || c != 275_000 {
		t.Errorf("cost %d", c)
	}
	if _, ok := WorstCase("gemini-9", m, 1024); ok {
		t.Error("an unpriced model was priced")
	}
}
