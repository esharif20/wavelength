package httpapi

import (
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/search"
)

// PackerHandler is the whole of the jobs-packer service: the api image run
// with ROLE=packer. Packing reads every archived job of 30 days, which on
// the api's single instance (one index writer) starved owner requests into
// 429s, so it runs in its own private service. Cloud Run IAM admits only
// the Scheduler's identity; there is no other route. After packing it
// writes the archive snapshot (search/snapshot.go).
func PackerHandler(a *search.Archive) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })
	m.HandleFunc("POST /admin/pack-jobs", func(w http.ResponseWriter, r *http.Request) {
		days, err := a.Pack(r.Context(), search.MaxDays)
		if err != nil {
			writeErr(w, r, err)
			return
		}
		if days == nil {
			days = []string{}
		}
		// The snapshot a cold api answers its first reads from. A failure
		// is a 500 so the Scheduler retries; packing again is idempotent.
		n, err := a.WriteSnapshot(r.Context())
		if err != nil {
			writeErr(w, r, err)
			return
		}
		writeJSON(w, 200, map[string]any{"packed": days, "snapshot": n})
	})
	return m
}
