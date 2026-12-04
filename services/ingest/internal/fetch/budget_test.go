package fetch

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A body slower than the client's timeout is cut off, unless the request
// carries a longer budget (the Workable feed, 2026-12-04 15:47).
func TestBudgetLetsOneRequestReadALongBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "start ")
		w.(http.Flusher).Flush()
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, "end")
	}))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	c.HTTP.Timeout = 100 * time.Millisecond
	read := func(ctx context.Context) (string, error) {
		resp, err := c.Get(ctx, srv.URL, Validators{})
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	if _, err := read(context.Background()); err == nil {
		t.Fatal("the default timeout should cut the slow body")
	}
	got, err := read(WithBudget(context.Background(), 2*time.Second))
	if err != nil || got != "start end" {
		t.Fatalf("with a budget: %q %v", got, err)
	}
	if c.HTTP.Timeout != 100*time.Millisecond {
		t.Fatal("the shared client changed")
	}
	// A budget shorter than the client's own timeout changes nothing.
	if c.httpFor(WithBudget(context.Background(), time.Millisecond)) != c.HTTP {
		t.Fatal("a shorter budget made a new client")
	}
}
