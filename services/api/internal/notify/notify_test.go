package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/esharif20/wavelength/services/api/internal/notify"
)

func TestFCMSendsWebPushWithAbsoluteLink(t *testing.T) {
	var got map[string]any
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.Write([]byte(`{"name":"x"}`))
	}))
	defer srv.Close()
	f := notify.FCM{HTTP: srv.Client(), Project: "p1", AppURL: "https://app.example/", Endpoint: srv.URL}
	err := f.Send(context.Background(), "tok", notify.Message{Title: "T", Body: "B", Link: "/#/tailor/e1", Kind: "ladder_ready", EventID: "e1"})
	if err != nil || path != "/v1/projects/p1/messages:send" {
		t.Fatalf("%v %s", err, path)
	}
	msg := got["message"].(map[string]any)
	web := msg["webpush"].(map[string]any)
	if msg["token"] != "tok" || web["fcm_options"].(map[string]any)["link"] != "https://app.example/#/tailor/e1" ||
		web["notification"].(map[string]any)["title"] != "T" {
		t.Fatalf("payload %v", got)
	}
}

func TestFCMReportsDeadTokens(t *testing.T) {
	for _, c := range []struct {
		code int
		body string
		dead bool
	}{
		{404, `{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`, true},
		{400, `{"error":{"status":"INVALID_ARGUMENT"}}`, true},
		{503, `{"error":{"status":"UNAVAILABLE"}}`, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.code)
			w.Write([]byte(c.body))
		}))
		err := notify.FCM{HTTP: srv.Client(), Project: "p", Endpoint: srv.URL}.Send(context.Background(), "t", notify.Message{})
		srv.Close()
		if err == nil || errors.Is(err, notify.ErrUnregistered) != c.dead {
			t.Errorf("%d: %v", c.code, err)
		}
	}
}
