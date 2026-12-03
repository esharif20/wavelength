package cvedit_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/cvedit"
)

func TestLatexClientMapsReplies(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.Path
		switch {
		case r.URL.Path == "/health":
			w.WriteHeader(200)
		case strings.Contains(string(b), "ok"):
			w.Header().Set("X-Compile-Ms", "640")
			_, _ = w.Write([]byte("%PDF-1.5"))
		case strings.Contains(string(b), "bad"):
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"code":"invalid","message":"did not compile","line":7,"errors":["! Missing $ inserted."]}`))
		case strings.Contains(string(b), "slow"):
			w.WriteHeader(422)
			_, _ = w.Write([]byte(`{"code":"timeout","message":"compilation exceeded 10s"}`))
		default:
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	l := &cvedit.Latex{URL: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()
	pdf, ms, err := l.Compile(ctx, "ok")
	if err != nil || string(pdf) != "%PDF-1.5" || ms != 640 || got != "POST /compile" {
		t.Fatalf("%q %d %v %s", pdf, ms, err, got)
	}
	var ce *cvedit.CompileError
	if _, _, err := l.Compile(ctx, "bad"); !errors.As(err, &ce) || ce.Status != 400 || *ce.Line != 7 || ce.Errors[0] != "! Missing $ inserted." {
		t.Fatalf("%v", err)
	}
	if _, _, err := l.Compile(ctx, "slow"); !errors.As(err, &ce) || ce.Status != 422 || ce.Code != "timeout" {
		t.Fatalf("%v", err)
	}
	if _, _, err := l.Compile(ctx, "down SECRET"); err == nil || errors.As(err, &ce) || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("%v", err)
	}
	if err := l.Warm(ctx); err != nil || got != "GET /health" {
		t.Fatalf("%v %s", err, got)
	}
}
