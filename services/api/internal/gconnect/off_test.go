package gconnect

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Not configured: the list route says so with a 200, never a 404 the browser logs on every Profile load.
func TestRegisterOffAnswersOff(t *testing.T) {
	m := http.NewServeMux()
	RegisterOff(nil, m)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("GET", "/google/connections", nil))
	var got struct {
		Off         bool  `json:"off"`
		Connections []any `json:"connections"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || !got.Off || got.Connections == nil {
		t.Fatalf("got %d %s", w.Code, w.Body.String())
	}
	// Only the read: connecting still needs the real routes.
	w = httptest.NewRecorder()
	m.ServeHTTP(w, httptest.NewRequest("POST", "/google/connections", nil))
	if w.Code == 200 {
		t.Fatalf("POST answered %d while off", w.Code)
	}
}
