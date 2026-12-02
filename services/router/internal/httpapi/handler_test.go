package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/router/internal/route"
)

type fakeRouter struct {
	err    error
	faults []string
}

func (f *fakeRouter) Route(_ context.Context, ev *route.Event) (*route.Matches, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &route.Matches{EventID: ev.EventID, Matches: []route.Match{{SubID: "s1", Score: 0.8, Threshold: 0.6}},
		Route: route.Route{Mode: route.ModeSharded}}, nil
}

func (f *fakeRouter) SetFault(_ context.Context, worker string, req *wavelengthv1.FaultRequest) error {
	if worker == "matcher-9" {
		return fmt.Errorf("%w: unknown worker", route.ErrPermanent)
	}
	if worker == "matcher-down" {
		return errors.New("connection refused")
	}
	f.faults = append(f.faults, fmt.Sprintf("%s:%s:%d", worker, req.GetKind(), req.GetDelayMs()))
	return nil
}

type fakePub struct {
	err  error
	msgs [][]byte
}

func (p *fakePub) Publish(_ context.Context, data []byte) error {
	if p.err != nil {
		return p.err
	}
	p.msgs = append(p.msgs, data)
	return nil
}

func pushBody(data string) string {
	return fmt.Sprintf(`{"message":{"data":%q,"messageId":"1"},"subscription":"projects/p/subscriptions/router-push"}`,
		base64.StdEncoding.EncodeToString([]byte(data)))
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w
}

func TestPush(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		routeErr  error
		pubErr    error
		code      int
		published int
	}{
		{"routes and publishes", pushBody(`{"event_id":"e1","vector":[1,0]}`), nil, nil, 204, 1},
		{"bad envelope is acked", `not json`, nil, nil, 204, 0},
		{"bad event is acked", pushBody(`{"event_id":`), nil, nil, 204, 0},
		{"permanent route error is acked", pushBody(`{"event_id":"e1"}`), fmt.Errorf("%w: bad", route.ErrPermanent), nil, 204, 0},
		{"transient route error is retried", pushBody(`{"event_id":"e1"}`), errors.New("gcs down"), nil, 503, 0},
		{"publish error is retried", pushBody(`{"event_id":"e1"}`), nil, errors.New("pubsub down"), 503, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pub := &fakePub{err: tc.pubErr}
			w := do(New(&fakeRouter{err: tc.routeErr}, pub), "POST", "/push", tc.body)
			if w.Code != tc.code || len(pub.msgs) != tc.published {
				t.Fatalf("code %d published %d, want %d %d", w.Code, len(pub.msgs), tc.code, tc.published)
			}
			if tc.published == 1 {
				var m map[string]any
				json.Unmarshal(pub.msgs[0], &m)
				if m["event_id"] != "e1" || m["matches"] == nil || m["route"] == nil {
					t.Fatalf("published %s", pub.msgs[0])
				}
			}
		})
	}
}

func TestHealthz(t *testing.T) {
	for _, p := range []string{"/healthz", "/health"} {
		w := do(New(&fakeRouter{}, &fakePub{}), "GET", p, "")
		if w.Code != 200 || strings.TrimSpace(w.Body.String()) != `{"ok":true}` {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body)
		}
	}
}

func TestAdminFaults(t *testing.T) {
	cases := []struct {
		body string
		code int
		want string
	}{
		{`{"worker":"matcher-1","kind":"delay","delay_ms":100}`, 200, "matcher-1:KIND_DELAY:100"},
		{`{"worker":"matcher-1","kind":"unavailable"}`, 200, "matcher-1:KIND_UNAVAILABLE:0"},
		{`{"worker":"matcher-1","kind":"none"}`, 200, "matcher-1:KIND_NONE:0"},
		{`{"worker":"matcher-1","kind":"delay"}`, 400, ""},
		{`{"worker":"matcher-1","kind":"explode"}`, 400, ""},
		{`{`, 400, ""},
		{`{"worker":"matcher-9","kind":"none"}`, 404, ""},
		{`{"worker":"matcher-down","kind":"none"}`, 502, ""},
	}
	for _, tc := range cases {
		r := &fakeRouter{}
		w := do(New(r, &fakePub{}), "POST", "/admin/faults", tc.body)
		if w.Code != tc.code {
			t.Errorf("%s: code %d want %d (%s)", tc.body, w.Code, tc.code, w.Body)
		}
		if tc.want != "" && (len(r.faults) != 1 || r.faults[0] != tc.want) {
			t.Errorf("%s: forwarded %v", tc.body, r.faults)
		}
		if tc.code >= 400 {
			var e map[string]string
			if json.Unmarshal(w.Body.Bytes(), &e); e["code"] == "" || e["message"] == "" {
				t.Errorf("%s: error body %s", tc.body, w.Body)
			}
		}
	}
}
