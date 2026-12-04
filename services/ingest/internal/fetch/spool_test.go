package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A spooled GET has the whole body read (and the connection done with) before Get returns, asks for
// gzip, gunzips on read, and refuses a body over its bound.
func TestSpoolReadsTheWholeBodyFirst(t *testing.T) {
	want := strings.Repeat("<job>row</job>", 1<<19) // 7 MB, over one 4 MB chunk
	var zipped bytes.Buffer
	zw := gzip.NewWriter(&zipped)
	io.WriteString(zw, want)
	zw.Close()
	finished := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(finished)
		if r.Header.Get("Accept-Encoding") != "gzip" {
			t.Errorf("Accept-Encoding %q", r.Header.Get("Accept-Encoding"))
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(zipped.Bytes())
	}))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	resp, err := c.Get(WithSpool(context.Background(), 64<<20), srv.URL, Validators{})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("Get returned before the server finished sending")
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil || string(got) != want {
		t.Fatalf("got %d bytes, err %v", len(got), err)
	}
	if _, err := c.Get(WithSpool(context.Background(), int64(zipped.Len()-1)), srv.URL, Validators{}); err == nil || !strings.Contains(err.Error(), "body over") {
		t.Fatalf("over the bound: %v", err)
	}
}

// A server that ignores gzip still works when spooled.
func TestSpoolPlainBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "plain") }))
	defer srv.Close()
	c := New("test")
	c.Interval = 0
	resp, err := c.Get(WithSpool(context.Background(), 1<<20), srv.URL, Validators{})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(resp.Body); string(b) != "plain" {
		t.Fatalf("%q", b)
	}
}
