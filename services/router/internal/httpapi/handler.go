// Package httpapi is the router's HTTP surface: the events.embedded push
// endpoint, Lab fault forwarding and /healthz.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/router/internal/pubsub"
	"github.com/esharif20/wavelength/services/router/internal/route"
)

// Publisher sends one message to the matches topic.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Router is the part of route.Router the handlers use.
type Router interface {
	Route(ctx context.Context, ev *route.Event) (*route.Matches, error)
	SetFault(ctx context.Context, worker string, req *wavelengthv1.FaultRequest) error
}

// New returns the router's HTTP handler.
func New(r Router, pub Publisher) http.Handler {
	h := &handler{r: r, pub: pub}
	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
	// Cloud Run's front end answers /healthz itself (paths ending in z are
	// reserved), so /health is the path that reaches the container there.
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /health", health)
	mux.HandleFunc("POST /push", h.push)
	mux.HandleFunc("POST /admin/faults", h.faults)
	return mux
}

type handler struct {
	r   Router
	pub Publisher
}

// push acks (2xx) Events that can never be routed and returns 503 for
// transient failures so Pub/Sub redelivers. Redelivery republishes the
// same Matches; the api's create-if-absent Delivery write makes that a
// no-op.
func (h *handler) push(w http.ResponseWriter, req *http.Request) {
	p, err := pubsub.DecodePush(req.Body)
	if err != nil {
		slog.Error("drop push: bad envelope", "err", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var ev route.Event
	if err := json.Unmarshal(p.Message.Data, &ev); err != nil {
		slog.Error("drop push: bad event", "message_id", p.Message.MessageID, "err", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	m, err := h.r.Route(req.Context(), &ev)
	if errors.Is(err, route.ErrPermanent) {
		slog.Error("drop event", "event_id", ev.EventID, "err", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		slog.Warn("route failed, will retry", "event_id", ev.EventID, "err", err)
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	data, err := json.Marshal(m)
	if err != nil {
		slog.Error("drop event: encode matches", "event_id", ev.EventID, "err", err)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := h.pub.Publish(req.Context(), data); err != nil {
		slog.Warn("publish failed, will retry", "event_id", ev.EventID, "err", err)
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	slog.Info("routed", "event_id", ev.EventID, "mode", m.Route.Mode, "matches", len(m.Matches),
		"calls", len(m.Route.Calls), "degraded", m.Route.Degraded, "index_version", m.IndexVersion)
	w.WriteHeader(http.StatusNoContent)
}

type faultBody struct {
	Worker  string `json:"worker"`
	Kind    string `json:"kind"`
	DelayMs int32  `json:"delay_ms"`
}

var faultKinds = map[string]wavelengthv1.FaultRequest_Kind{
	"none":        wavelengthv1.FaultRequest_KIND_NONE,
	"delay":       wavelengthv1.FaultRequest_KIND_DELAY,
	"unavailable": wavelengthv1.FaultRequest_KIND_UNAVAILABLE,
}

// faults forwards {worker, kind, delay_ms} to that matcher's SetFault. The
// api applies a Lab run's faults through here at run start and sends kind
// "none" for each faulted worker when the run is done.
func (h *handler) faults(w http.ResponseWriter, req *http.Request) {
	var b faultBody
	if err := json.NewDecoder(req.Body).Decode(&b); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid", "body: "+err.Error())
		return
	}
	kind, ok := faultKinds[b.Kind]
	if !ok {
		writeErr(w, http.StatusBadRequest, "invalid", `kind must be "none", "delay" or "unavailable"`)
		return
	}
	if kind == wavelengthv1.FaultRequest_KIND_DELAY && b.DelayMs <= 0 {
		writeErr(w, http.StatusBadRequest, "invalid", "delay_ms must be > 0 for kind delay")
		return
	}
	err := h.r.SetFault(req.Context(), b.Worker, &wavelengthv1.FaultRequest{Kind: kind, DelayMs: b.DelayMs})
	switch {
	case errors.Is(err, route.ErrPermanent):
		writeErr(w, http.StatusNotFound, "not_found", err.Error())
	case err != nil:
		writeErr(w, http.StatusBadGateway, "unavailable", err.Error())
	default:
		slog.Info("fault forwarded", "worker", b.Worker, "kind", b.Kind, "delay_ms", b.DelayMs)
		writeJSON(w, http.StatusOK, b)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, c, msg string) {
	writeJSON(w, code, map[string]string{"code": c, "message": msg})
}
