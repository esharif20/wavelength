package tailor_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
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
