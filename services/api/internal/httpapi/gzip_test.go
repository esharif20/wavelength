package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http/httptest"
	"testing"
)

// A large answer goes gzipped to a client that takes gzip, and as is to
// one that does not or when it is small.
func TestWriteGzip(t *testing.T) {
	big := bytes.Repeat([]byte(`{"title":"AI Engineer"},`), 200)
	for _, c := range []struct {
		enc  string
		body []byte
		gz   bool
	}{{"gzip, br", big, true}, {"", big, false}, {"gzip", []byte(`{}`), false}} {
		r := httptest.NewRequest("POST", "/search", nil)
		r.Header.Set("Accept-Encoding", c.enc)
		w := httptest.NewRecorder()
		writeGzip(w, r, c.body)
		got := w.Body.Bytes()
		if c.gz {
			if w.Header().Get("Content-Encoding") != "gzip" {
				t.Fatalf("%q: not gzipped", c.enc)
			}
			zr, err := gzip.NewReader(bytes.NewReader(got))
			if err != nil {
				t.Fatal(err)
			}
			if got, err = io.ReadAll(zr); err != nil {
				t.Fatal(err)
			}
		} else if w.Header().Get("Content-Encoding") != "" {
			t.Fatalf("%q: gzipped a body it should not", c.enc)
		}
		if w.Code != 200 || !bytes.Equal(got, c.body) {
			t.Fatalf("%q: code %d, body differs", c.enc, w.Code)
		}
	}
}
