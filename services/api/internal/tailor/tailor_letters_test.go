package tailor_test

import (
	"context"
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
