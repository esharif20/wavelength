package core

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// FillPick is one archived job the inbox fill (JR-41) delivers.
type FillPick struct {
	EventID     string
	Title       string
	URL         string
	PublishedAt string
	CompanyID   string
	CompanyName string
	Attrs       map[string]string
	Vector      []float64
	Score       float64
	// Skills, Stated and Salary (JSON, nil if none) feed the verdict the
	// delivery records, the same inputs search judges by.
	Skills []string
	Stated []store.Stated
	Salary json.RawMessage
}

// DeliverFill writes picks as Deliveries on the profile subscription subID,
// through the same path as a routed match (radar check, explanation,
// requirement fit). Route mode "fill" marks them. It returns how many were
// new.
func (s *Service) DeliverFill(ctx context.Context, subID string, threshold float64, picks []FillPick) (int, error) {
	now := s.now().UTC().Format(time.RFC3339Nano)
	n := 0
	for _, p := range picks {
		m := Matches{EventID: p.EventID, Vector: p.Vector, Route: store.Route{Mode: "fill", Shards: []int{}, Calls: []store.Call{}},
			Event: EventInfo{Source: sourceOf(p.URL), URL: p.URL, Title: p.Title, PublishedAt: p.PublishedAt,
				JobInfo: JobInfo{Kind: "job", Lifecycle: "opened", Remote: p.Attrs["remote"], Seniority: p.Attrs["seniority"],
					Field: p.Attrs["field"], RoleType: p.Attrs["role_type"], LevelSource: p.Attrs["level_source"], LevelEvidence: p.Attrs["level_evidence"], Skills: p.Skills, Stated: p.Stated, Salary: p.Salary}}}
		if sp, err := strconv.ParseBool(p.Attrs["sponsor"]); err == nil {
			m.Event.Sponsor = &sp
		}
		if p.CompanyName != "" || p.CompanyID != "" {
			m.Event.Company = &struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			}{p.CompanyID, p.CompanyName}
		}
		if c := p.Attrs["country"]; c != "" {
			m.Event.Location = &struct {
				Raw     string  `json:"raw"`
				Country *string `json:"country"`
				City    *string `json:"city"`
			}{Country: &c}
		}
		if u := p.URL; u != "" {
			m.Event.ApplyURL = &u
		}
		// Requirement fit is left for the inbox to compute when it shows the
		// job (lazyFits): embedding every pick's requirements here made a
		// fill take a minute.
		// The Firestore store fills in the ID even for a missing doc, so
		// "new" is judged by ErrNotFound, not by an empty ID.
		_, berr := s.Store.GetDelivery(ctx, store.DeliveryID(subID, p.EventID))
		if err := s.deliver(ctx, m, Match{SubID: subID, Score: p.Score, Threshold: threshold}, now); err != nil {
			return n, err
		}
		if errors.Is(berr, store.ErrNotFound) {
			if _, err := s.Store.GetDelivery(ctx, store.DeliveryID(subID, p.EventID)); err == nil {
				n++
			}
		}
	}
	return n, nil
}

func (s *Service) storedRequirements(ctx context.Context, eventID string) []string {
	b, _, err := s.Blob.Get(ctx, jobTextKey(eventID))
	if err != nil {
		// A job with no stored text (or a read error) just gets no fit.
		return nil
	}
	var j struct {
		Requirements []string `json:"requirements"`
	}
	_ = json.Unmarshal(b, &j)
	return j.Requirements
}

// sourceOf names the board a job URL is on; the archive keeps no source.
func sourceOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "board"
	}
	h := strings.ToLower(u.Hostname())
	for _, k := range []string{"greenhouse", "lever", "ashby", "workable", "linkedin"} {
		if strings.Contains(h, k) {
			return k
		}
	}
	if strings.Contains(h, "ycombinator") {
		return "hn_hiring"
	}
	return "board"
}

// SetFillStats records the last fill's counts on the profile.
func (s *Service) SetFillStats(ctx context.Context, uid string, st store.FillStats) error {
	defer s.lockUser(uid)()
	p, err := s.Store.GetProfile(ctx, uid)
	if err != nil {
		return err
	}
	p.FillStats = &st
	return s.Store.PutProfile(ctx, p)
}

// lazyFits fills in requirement fit for the fill deliveries the inbox is
// about to show, with one embedding call for all of them, and stores it so
// it is computed once. A failure only leaves the fit out.
func (s *Service) lazyFits(ctx context.Context, uid string, items []InboxItem) {
	type need struct {
		i    int
		reqs []string
	}
	var needs []need
	var all []string
	for i, it := range items {
		if it.Route.Mode != "fill" || len(it.RequirementFit) > 0 {
			continue
		}
		reqs := s.storedRequirements(ctx, it.EventID)
		if len(reqs) == 0 {
			continue
		}
		needs = append(needs, need{i, reqs})
		all = append(all, reqs...)
	}
	if len(needs) == 0 {
		return
	}
	// Warm the requirement cache in one call; requirementFit then hits it.
	if _, err := s.requirementVectors(ctx, dedupe(all)); err != nil {
		slog.Warn("lazy requirement fit", "err", err)
		return
	}
	for _, n := range needs {
		fit, err := s.requirementFit(ctx, uid, n.reqs)
		if err != nil || len(fit) == 0 {
			continue
		}
		items[n.i].RequirementFit = fit
		if err := s.Store.SetRequirementFit(ctx, items[n.i].ID, fit); err != nil {
			slog.Warn("store requirement fit", "err", err)
		}
	}
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
