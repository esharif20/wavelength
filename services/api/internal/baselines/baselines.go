// Package baselines answers GET /baselines: for each job a baseline (a
// LinkedIn alert email, or a job the owner captured by hand) showed the
// owner, did Wavelength already have it, and how much earlier.
//
// Rows are baseline_sightings, written once by lane jobs (JR-38a). This
// package only reads them, so it holds no state and never writes.
package baselines

import (
	"context"
	"sort"
	"time"

	"cloud.google.com/go/firestore"
)

// Sources of a sighting.
const (
	SourceLinkedIn = "linkedin_alert"
	SourceCapture  = "capture"
)

// DefaultDays and MaxDays bound the ?days= window.
const (
	DefaultDays = 30
	MaxDays     = 365
)

// recentMax is how many sighting rows /baselines returns in "recent".
const recentMax = 50

// Sighting is one baseline_sightings document.
type Sighting struct {
	UID        string     `firestore:"uid" json:"-"`
	EventID    string     `firestore:"event_id" json:"event_id"`
	Source     string     `firestore:"source" json:"source"`
	BaselineAt time.Time  `firestore:"baseline_at" json:"baseline_at"`
	OursFirst  *time.Time `firestore:"ours_first_seen" json:"ours_first_seen"`
	LeadS      *int64     `firestore:"lead_s" json:"lead_s"`
	CompanyID  string     `firestore:"company_id" json:"company_id"`
	Company    string     `firestore:"company" json:"company"`
	Title      string     `firestore:"title" json:"title"`
	CreatedAt  time.Time  `firestore:"created_at" json:"created_at"`
}

// Source reads a user's sightings; implementations return them in any order.
type Source interface {
	ListSightings(ctx context.Context, uid string, since time.Time) ([]Sighting, error)
}

// FirestoreSource reads baseline_sightings. It filters by uid only and
// applies the window in memory, which avoids a composite index.
type FirestoreSource struct{ C *firestore.Client }

func (f FirestoreSource) ListSightings(ctx context.Context, uid string, since time.Time) ([]Sighting, error) {
	docs, err := f.C.Collection("baseline_sightings").Where("uid", "==", uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Sighting, 0, len(docs))
	for _, d := range docs {
		var s Sighting
		if d.DataTo(&s) != nil || s.BaselineAt.Before(since) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

// Stats summarises one baseline source.
type Stats struct {
	Seen        int   `json:"seen"`          // jobs the baseline showed
	HadFirst    int   `json:"had_first"`     // Wavelength had it strictly before the baseline
	Missed      int   `json:"missed"`        // Wavelength did not have it
	LeadMedianS int64 `json:"lead_median_s"` // over jobs we had first; 0 when none
	LeadP90S    int64 `json:"lead_p90_s"`
}

// MissedCompany counts missed jobs per company.
type MissedCompany struct {
	CompanyID string `json:"company_id"`
	Company   string `json:"company"`
	Count     int    `json:"count"`
}

// Response is GET /baselines.
type Response struct {
	Days            int             `json:"days"`
	LinkedIn        Stats           `json:"linkedin"`
	Capture         Stats           `json:"capture"`
	Recent          []Sighting      `json:"recent"`
	MissedCompanies []MissedCompany `json:"missed_companies"`
}

// Service answers GET /baselines.
type Service struct {
	Source Source
	Now    func() time.Time
}

// Baselines computes the response for uid over the last days days.
func (s *Service) Baselines(ctx context.Context, uid string, days int) (Response, error) {
	if days <= 0 {
		days = DefaultDays
	}
	if days > MaxDays {
		days = MaxDays
	}
	since := s.Now().Add(-time.Duration(days) * 24 * time.Hour)
	rows, err := s.Source.ListSightings(ctx, uid, since)
	if err != nil {
		return Response{}, err
	}
	return Summarise(rows, days), nil
}

// Summarise is the pure part: rows are already inside the window.
func Summarise(rows []Sighting, days int) Response {
	sort.Slice(rows, func(i, j int) bool { return rows[i].BaselineAt.After(rows[j].BaselineAt) })
	res := Response{Days: days, Recent: []Sighting{}, MissedCompanies: []MissedCompany{}}
	var li, cp []int64
	missed := map[string]*MissedCompany{}
	for _, r := range rows {
		var st *Stats
		var leads *[]int64
		switch r.Source {
		case SourceLinkedIn:
			st, leads = &res.LinkedIn, &li
		case SourceCapture:
			st, leads = &res.Capture, &cp
		default:
			continue
		}
		st.Seen++
		switch {
		case r.OursFirst == nil || r.LeadS == nil:
			st.Missed++
			key := r.CompanyID
			if key == "" {
				key = r.Company
			}
			if key != "" {
				m := missed[key]
				if m == nil {
					m = &MissedCompany{CompanyID: r.CompanyID, Company: r.Company}
					missed[key] = m
				}
				m.Count++
			}
		case *r.LeadS > 0:
			st.HadFirst++
			*leads = append(*leads, *r.LeadS)
		}
		if len(res.Recent) < recentMax {
			res.Recent = append(res.Recent, r)
		}
	}
	res.LinkedIn.LeadMedianS, res.LinkedIn.LeadP90S = percentile(li, 0.5), percentile(li, 0.9)
	res.Capture.LeadMedianS, res.Capture.LeadP90S = percentile(cp, 0.5), percentile(cp, 0.9)
	for _, m := range missed {
		res.MissedCompanies = append(res.MissedCompanies, *m)
	}
	sort.Slice(res.MissedCompanies, func(i, j int) bool {
		a, b := res.MissedCompanies[i], res.MissedCompanies[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Company < b.Company
	})
	return res
}

// percentile is nearest-rank on a copy; 0 for an empty slice.
func percentile(v []int64, p float64) int64 {
	if len(v) == 0 {
		return 0
	}
	c := append([]int64(nil), v...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	rank := int(p*float64(len(c))+0.9999999) - 1
	if rank < 0 {
		rank = 0
	}
	if rank >= len(c) {
		rank = len(c) - 1
	}
	return c[rank]
}
