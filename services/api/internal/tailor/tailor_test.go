package tailor_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

// QA B4: tailor answers 502 when Gemini is down (and 503 while a run
// holds the lease); both mean "try again", not an internal error.
func TestCoverStreamModelDownIsUnavailable(t *testing.T) {
	for _, code := range []int{502, 503} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(code)
			w.Write([]byte(`{"code":"error","message":"the model is unavailable"}`))
		}))
		c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
		_, err := c.CoverStream(context.Background(), tailor.CoverRequest{UID: "u", EventID: "e"})
		srv.Close()
		if !errors.Is(err, tailor.ErrUnavailable) {
			t.Errorf("%d: %v", code, err)
		}
	}
}

// e2e-live P0 #1: with no alternatives chosen the api sent "alts": null, which tailor's
// dict field rejects with a 422. Both maps must go out as JSON objects.
func TestRenderNeverSendsNullMaps(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Header().Set("X-Pages", "1")
		w.Header().Set("X-Overflow-Lines", "0")
		w.Write([]byte("%PDF"))
	}))
	defer srv.Close()
	c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
	if _, _, _, err := c.Render(context.Background(), "u", "e", nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"choices", "alts"} {
		if _, ok := got[k].(map[string]any); !ok {
			t.Errorf("%s = %#v, want an object", k, got[k])
		}
	}
}

// A 422 from FastAPI carries "detail", not "message": the error must still say something.
func TestRenderValidationErrorIsReadable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(422)
		w.Write([]byte(`{"detail":[{"loc":["body","alts"],"msg":"Input should be a valid dictionary","type":"dict_type"}]}`))
	}))
	defer srv.Close()
	c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
	_, _, _, err := c.Render(context.Background(), "u", "e", nil, nil)
	if !errors.Is(err, tailor.ErrInvalid) || !strings.Contains(err.Error(), "alts") {
		t.Errorf("err = %v, want ErrInvalid naming the field", err)
	}
}

func TestCoverParityPostsTheBodyAndMapsStatuses(t *testing.T) {
	status, path, got := 200, "", ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		got, _ = b["uid"].(string)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"scores":[]}`))
	}))
	defer srv.Close()
	c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
	raw, err := c.CoverParity(context.Background(), "links", map[string]any{"uid": "alice"})
	if err != nil || path != "/cover/links" || got != "alice" || string(raw) != `{"scores":[]}` {
		t.Fatalf("%s %s %s %v", raw, path, got, err)
	}
	for code, want := range map[int]error{404: tailor.ErrNotFound, 429: tailor.ErrFastSpent, 503: tailor.ErrUnavailable, 422: tailor.ErrInvalid} {
		status = code
		if _, err := c.CoverParity(context.Background(), "realize", map[string]any{}); !errors.Is(err, want) {
			t.Fatalf("%d: %v", code, err)
		}
	}
}
