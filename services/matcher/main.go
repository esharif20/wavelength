// Command matcher serves the Matcher gRPC API and GET /healthz on one port.
// Cloud Run exposes a single port, so gRPC and HTTP/1 share it over h2c.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"google.golang.org/grpc"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
	"github.com/esharif20/wavelength/services/matcher/internal/matcher"
	"github.com/esharif20/wavelength/services/matcher/internal/snapshot"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	workerID := os.Getenv("WORKER_ID")
	if workerID == "" {
		slog.Error("WORKER_ID is required")
		os.Exit(1)
	}
	store, err := snapshot.NewGCS(ctx, env("GCS_BUCKET", "wavelength-local"), os.Getenv("STORAGE_EMULATOR_HOST"))
	if err != nil {
		slog.Error("snapshot store", "err", err)
		os.Exit(1)
	}
	srv := matcher.New(workerID, store)
	// A failed start load is not fatal: the first Match carrying a newer
	// index_version retries it.
	if _, err := srv.Reload(ctx); err != nil {
		slog.Warn("initial index load failed", "err", err)
	}

	g := grpc.NewServer()
	wavelengthv1.RegisterMatcherServer(g, srv)

	mux := http.NewServeMux()
	health := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}
	// Cloud Run's front end answers /healthz itself (paths ending in z are
	// reserved), so /health is the path that reaches the container there.
	mux.HandleFunc("GET /healthz", health)
	mux.HandleFunc("GET /health", health)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor == 2 && strings.HasPrefix(r.Header.Get("Content-Type"), "application/grpc") {
			g.ServeHTTP(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})

	var protocols http.Protocols
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)
	hs := &http.Server{Addr: ":" + env("PORT", "9000"), Handler: h, Protocols: &protocols}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	slog.Info("matcher listening", "worker", workerID, "addr", hs.Addr)
	if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("serve", "err", err)
		os.Exit(1)
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
