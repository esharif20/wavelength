package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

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
		{400, `{"error":{"status":"INVALID_ARGUMENT","message":"The registration token is not a valid FCM registration token","details":[{"errorCode":"INVALID_ARGUMENT"}]}}`, true},
		// Review JR-32a (a): a payload error is ours, not the token's.
		{400, `{"error":{"status":"INVALID_ARGUMENT","message":"Invalid value at 'message.webpush.notification'","details":[{"errorCode":"INVALID_ARGUMENT"}]}}`, false},
		{400, `{"error":{"status":"INVALID_ARGUMENT"}}`, false},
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

func TestFCMTruncatesLongText(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
	}))
	defer srv.Close()
	long := strings.Repeat("é", 500)
	if err := (notify.FCM{HTTP: srv.Client(), Project: "p", Endpoint: srv.URL}).Send(context.Background(), "t",
		notify.Message{Title: long, Body: long}); err != nil {
		t.Fatal(err)
	}
	n := got["message"].(map[string]any)["webpush"].(map[string]any)["notification"].(map[string]any)
	title, body := n["title"].(string), n["body"].(string)
	if utf8.RuneCountInString(title) > notify.MaxTitle || utf8.RuneCountInString(body) > notify.MaxBody || !utf8.ValidString(title) {
		t.Fatalf("title %d body %d runes", utf8.RuneCountInString(title), utf8.RuneCountInString(body))
	}
}
