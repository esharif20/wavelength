package tailor_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/tailor"
)

// Cover v3: tailor's 429 "letters" (today's letters used) stays distinct from a spent model budget.
func TestCoverStream429Codes(t *testing.T) {
	for code, want := range map[string]error{"letters": tailor.ErrLetters, "budget": tailor.ErrBudget} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"code":"` + code + `","message":"x"}`))
		}))
		c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
		_, err := c.CoverStream(context.Background(), tailor.CoverRequest{UID: "u", EventID: "e"})
		srv.Close()
		if !errors.Is(err, want) || (code == "budget" && errors.Is(err, tailor.ErrLetters)) {
			t.Errorf("%s: %v", code, err)
		}
		if !errors.Is(err, tailor.ErrBudget) {
			t.Errorf("%s: a letters 429 is still a budget 429: %v", code, err)
		}
	}
}

func TestSteerSendsModeAndMapsCodes(t *testing.T) {
	cases := []struct {
		status int
		code   string
		want   error
	}{{404, "off", tailor.ErrSteerOff}, {404, "not_found", tailor.ErrNotFound}, {429, "fast_unavailable", tailor.ErrFastSpent},
		{429, "budget", tailor.ErrBudget}, {503, "model_unavailable", tailor.ErrUnavailable}, {422, "x", tailor.ErrInvalid}}
	for _, k := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(k.status)
			_, _ = w.Write([]byte(`{"code":"` + k.code + `","message":"x"}`))
		}))
		c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
		if _, err := c.Steer(context.Background(), "u", "e", "b", 0, "steer"); !errors.Is(err, k.want) {
			t.Errorf("%d %s: %v", k.status, k.code, err)
		}
		srv.Close()
	}
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(`{"draft":"d"}`))
	}))
	defer srv.Close()
	c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
	raw, err := c.Steer(context.Background(), "u", "e", "b", 2, "shorten")
	if err != nil || string(raw) != `{"draft":"d"}` || got["mode"] != "shorten" || got["requirement"] != float64(2) {
		t.Fatalf("%s %v %v", raw, err, got)
	}
}

func TestCoverStreamFastUnavailableIsFastSpent(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"code":"fast_unavailable","message":"x"}`))
	}))
	defer srv.Close()
	c := &tailor.Client{URL: srv.URL, HTTP: srv.Client()}
	if _, err := c.CoverStream(context.Background(), tailor.CoverRequest{UID: "u", EventID: "e", Fast: true}); !errors.Is(err, tailor.ErrFastSpent) {
		t.Fatalf("%v", err)
	}
	if got["fast"] != true {
		t.Fatalf("fast not sent: %v", got)
	}
}
