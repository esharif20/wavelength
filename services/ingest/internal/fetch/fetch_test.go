package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestConditionalGetAnd304(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(304)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Last-Modified", "Mon, 30 Nov 2026 10:00:00 GMT")
		io.WriteString(w, "body")
	}))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	resp, err := c.Get(context.Background(), srv.URL, Validators{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "body" || resp.Validators.ETag != `"v1"` || resp.Validators.LastModified == "" {
		t.Fatalf("got %q %+v", b, resp.Validators)
	}
	if _, err := c.Get(context.Background(), srv.URL, resp.Validators); !errors.Is(err, ErrNotModified) {
		t.Fatalf("want ErrNotModified, got %v", err)
	}
}

func TestErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) }))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	if _, err := c.Get(context.Background(), srv.URL, Validators{}); err == nil {
		t.Fatal("want error on 429")
	}
}

// Three calls to one host and one to another: the same-host calls are spaced
// by the interval, the other host is not held up.
func TestPerHostSpacing(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1000, 0)
	var slept []time.Duration
	c := &Client{Interval: time.Second, Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now },
		Sleep: func(_ context.Context, d time.Duration) error {
			mu.Lock()
			slept = append(slept, d)
			mu.Unlock()
			return nil
		}}
	for _, h := range []string{"a", "a", "b", "a"} {
		if err := c.wait(context.Background(), h); err != nil {
			t.Fatal(err)
		}
	}
	want := []time.Duration{time.Second, 2 * time.Second}
	if len(slept) != 2 || slept[0] != want[0] || slept[1] != want[1] {
		t.Fatalf("slept %v, want %v", slept, want)
	}
}

func TestPostSendsBodyAndNamesRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || string(b) != `{"a":1}` {
			w.WriteHeader(400)
			return
		}
		if r.URL.Path == "/limited" {
			w.WriteHeader(429)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	resp, err := c.Post(context.Background(), srv.URL+"/x", []byte(`{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(b) != "ok" {
		t.Fatalf("got %q", b)
	}
	if _, err := c.Post(context.Background(), srv.URL+"/limited", []byte(`{"a":1}`)); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want ErrRateLimited, got %v", err)
	}
}
