// Command router consumes events.embedded, matches each Event against the
// subscription index and publishes Matches.
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/esharif20/wavelength/services/router/internal/httpapi"
	"github.com/esharif20/wavelength/services/router/internal/matchers"
	"github.com/esharif20/wavelength/services/router/internal/pubsub"
	"github.com/esharif20/wavelength/services/router/internal/route"
	"github.com/esharif20/wavelength/services/router/internal/snapshot"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		slog.Error("router", "err", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	store, err := snapshot.NewGCS(ctx, env("GCS_BUCKET", "wavelength-local"), os.Getenv("STORAGE_EMULATOR_HOST"))
	if err != nil {
		return err
	}
	pub, err := pubsub.NewPublisher(ctx, env("GOOGLE_CLOUD_PROJECT", "wavelength-local"), "matches", os.Getenv("PUBSUB_EMULATOR_HOST"))
	if err != nil {
		return err
	}
	workers, err := matchers.Parse(os.Getenv("MATCHERS"))
	if err != nil {
		return err
	}
	clients, err := matchers.Dial(workers)
	if err != nil {
		return err
	}
	defer clients.Close()

	deadlineMs, err := strconv.Atoi(env("MATCH_DEADLINE_MS", "150"))
	if err != nil {
		return err
	}
	r := route.New(route.Config{Deadline: time.Duration(deadlineMs) * time.Millisecond}, store, clients)
	if _, err := r.Refresh(ctx, time.Now()); err != nil {
		slog.Warn("initial index load failed; the first event retries it", "err", err)
	}

	hs := &http.Server{Addr: ":" + env("PORT", "8002"), Handler: httpapi.New(r, pub)}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		hs.Shutdown(sctx)
	}()
	slog.Info("router listening", "addr", hs.Addr, "matchers", clients.Workers())
	if err := hs.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
