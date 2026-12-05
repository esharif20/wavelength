package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/companysig"

	"github.com/esharif20/wavelength/services/api/internal/search"
)

// titleBudget is how long one pack may spend embedding titles: the
// service's request timeout is 300 s, packing takes about a minute and the
// daily role families about 40 s.
const titleBudget = 90 * time.Second

// PackerHandler is the whole of the jobs-packer service: the api image run
// with ROLE=packer. Packing reads every archived job of 30 days, which on
// the api's single instance (one index writer) starved owner requests into
// 429s, so it runs in its own private service. Cloud Run IAM admits only
// the Scheduler's identity; there is no other route. After packing it
// writes the archive snapshot (search/snapshot.go) and, every
// EstimatesEvery, the pay estimates.
//
// Then it asks Wikidata about one batch of companies (companysig.Refresh);
// sig nil skips that. A failure there is logged, never a 500: a retry
// would pack again for nothing, and the next run asks again.
//
// Last, with titles set, it embeds the job titles that have no vector
// yet for at most titleBudget (search.WriteTitleVectors): the first
// backfill of about 18k titles spans a few runs. Once a day it then
// clusters them into role families (search.WriteFamilies). A failure is
// logged.
func PackerHandler(a *search.Archive, sig *companysig.Service, titles search.Embedder) http.Handler {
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
		// Pay estimates (search/estimates.go), at most every 6 hours. A
		// failure is logged: the next pack tries again, and search keeps
		// the last file.
		out := map[string]any{"packed": days, "snapshot": n}
		if rep, ran, err := a.WritePayEstimates(r.Context()); err != nil {
			slog.Warn("pay estimates", "err", err)
		} else if ran {
			out["pay_estimates"] = rep
		}
		asked := 0
		if sig != nil {
			if asked, err = sig.Refresh(r.Context()); err != nil {
				slog.Warn("company facts refresh", "err", err)
			}
		}
		out["company_facts_asked"] = asked
		if titles != nil {
			added, total, err := a.WriteTitleVectors(r.Context(), titles, titleBudget)
			if err != nil {
				slog.Warn("title vectors", "err", err)
			}
			out["titles_embedded"], out["titles_total"] = added, total
			// Role families from the titles, once a day (about 40 s).
			if n, ran, err := a.WriteFamilies(r.Context(), time.Now()); err != nil {
				slog.Warn("role families", "err", err)
			} else if ran {
				out["role_families"] = n
			}
		}
		writeJSON(w, 200, out)
	})
	return m
}
