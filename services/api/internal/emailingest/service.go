package emailingest

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"cloud.google.com/go/firestore"
)

// Publisher sends one Event to events.raw.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Skills tags a job with the shared taxonomy; nil means no skills.
type Skills interface {
	Extract(lines []string) []string
}

// Known is an Event already in events/{id}, as ingest stores it.
type Known struct {
	EventID      string `firestore:"-"`
	Kind         string `firestore:"kind"`
	CanonicalKey string `firestore:"canonical_key"`
	Lifecycle    string `firestore:"lifecycle"`
	SimHash      string `firestore:"simhash"`
	Title        string `firestore:"title"`
	Company      struct {
		Name string `firestore:"name"`
	} `firestore:"company"`
}

// Index finds stored jobs sharing a SimHash band with a new one.
type Index interface {
	SharingBand(ctx context.Context, bands []string) ([]Known, error)
}

// Seen is what ingest's dedupe reads from events/{id} (simhash_bands,
// canonical_key, source and so on). An alert's Event gets it too, so a
// board posting of the same job arriving later collapses into the alert's
// event_id instead of publishing a second card.
type Seen struct {
	EventID      string
	CanonicalKey string
	SourceID     string
	URL          string
	Title        string
	ContentHash  string
	SimHash      string
	Bands        []string
	Company      struct{ ID, Name string }
	Remote       string
	At           time.Time
}

// Recorder stores Seen; FirestoreIndex is one.
type Recorder interface {
	Remember(ctx context.Context, s Seen) error
}

// Service publishes the jobs in an alert email.
type Service struct {
	Index  Index
	Events Publisher
	Skills Skills
	Now    func() time.Time
}

// Result says what became of each job in the email.
type Result struct {
	Published []string `json:"published"`
	// Duplicates are jobs already open from an ATS board or an earlier
	// alert; the existing Event, which may carry the full ad, stands.
	Duplicates []string `json:"duplicates"`
}

// Ingest parses one alert email and publishes each new job as an Event with
// source linkedin_alert. Rejections are *Rejection; anything else is a
// server fault the script retries (event ids are stable, so a retry
// publishes the same Events and the delivery writer drops repeats).
func (s *Service) Ingest(ctx context.Context, from string, body io.Reader) (Result, error) {
	res := Result{Published: []string{}, Duplicates: []string{}}
	if !SenderOK(from) {
		return res, ErrSender
	}
	b, err := io.ReadAll(io.LimitReader(body, MaxBody+1))
	if err != nil {
		return res, err
	}
	if len(b) > MaxBody {
		return res, ErrSize
	}
	jobs, err := Parse(bytes.NewReader(b))
	if err != nil {
		return res, err
	}
	for _, j := range jobs {
		id, dup, err := s.one(ctx, j)
		if err != nil {
			return res, err
		}
		if dup {
			res.Duplicates = append(res.Duplicates, id)
		} else {
			res.Published = append(res.Published, id)
		}
	}
	return res, nil
}

func (s *Service) one(ctx context.Context, j Job) (string, bool, error) {
	place := ReadPlace(j.Location)
	h := SimHash(j.Company, j.Title, place.City)
	if s.Index != nil {
		known, err := s.Index.SharingBand(ctx, Bands(h))
		if err != nil {
			return "", false, fmt.Errorf("dedupe lookup: %w", err)
		}
		for _, k := range known {
			if k.Kind != "" && k.Kind != "job" || k.Lifecycle == "closed" {
				continue
			}
			if same(k, j, h) {
				return k.EventID, true, nil
			}
		}
	}
	key := CanonicalKey(j.Company, j.Title, place.City)
	id := EventID(key)
	now := s.Now().UTC()
	// An alert has no ad body, so the embed text is the title alone.
	text := j.Title
	skills := []string{}
	if s.Skills != nil {
		if got := s.Skills.Extract([]string{text}); got != nil {
			skills = got
		}
	}
	var country, city any
	if place.Country != "" {
		country = place.Country
	}
	if place.City != "" {
		city = place.City
	}
	url := j.URL()
	ev := map[string]any{
		"event_id": id, "kind": "job", "source": "linkedin_alert", "source_id": j.JobID,
		"url": url, "title": j.Title, "text": text, "published_at": now.Format(time.RFC3339),
		"content_hash": hexSum(j.Title + "\n" + text),
		"company":      map[string]string{"id": CompanyName(j.Company), "name": j.Company},
		"location":     map[string]any{"raw": place.Raw, "country": country, "city": city},
		"remote":       place.Remote, "seniority": "unknown", "salary": nil, "closes_at": nil,
		"apply_url": url, "ats": nil, "sponsor": nil, "canonical_key": key, "lifecycle": "opened",
		"requirements": []string{}, "responsibilities": []string{}, "skills": skills,
		"trace": map[string]string{"published_at": now.Format(time.RFC3339Nano)},
	}
	data, _ := json.Marshal(ev)
	if err := s.Events.Publish(ctx, data); err != nil {
		return "", false, fmt.Errorf("publish alert job: %w", err)
	}
	// Recorded after the publish, so a board posting never collapses into
	// an Event that did not go out. A failure here is a 5xx: the script
	// retries and the same event_id is published again.
	if r, ok := s.Index.(Recorder); ok {
		seen := Seen{EventID: id, CanonicalKey: key, SourceID: j.JobID, URL: url, Title: j.Title,
			ContentHash: ev["content_hash"].(string), SimHash: fmt.Sprintf("%016x", h), Bands: Bands(h),
			Remote: place.Remote, At: now}
		seen.Company.ID, seen.Company.Name = CompanyName(j.Company), j.Company
		if err := r.Remember(ctx, seen); err != nil {
			return "", false, fmt.Errorf("record alert job: %w", err)
		}
	}
	return id, false, nil
}

// same is ingest's near-duplicate test, plus an exact company and title
// match so a city written differently by LinkedIn and the board still
// collapses into the board's Event.
func same(k Known, j Job, h uint64) bool {
	if kh, err := parseHex64(k.SimHash); err == nil && Near(h, kh) {
		return true
	}
	return k.Company.Name != "" && CompanyName(k.Company.Name) == CompanyName(j.Company) && Normalise(k.Title) == Normalise(j.Title)
}

func parseHex64(s string) (uint64, error) {
	var h uint64
	if len(s) != 16 {
		return 0, fmt.Errorf("bad simhash")
	}
	_, err := fmt.Sscanf(s, "%016x", &h)
	return h, err
}

func hexSum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// FirestoreIndex reads ingest's events docs (simhash_bands is written by
// ingest for every job it publishes, and by Remember for alert jobs).
type FirestoreIndex struct{ C *firestore.Client }

func (f FirestoreIndex) SharingBand(ctx context.Context, bands []string) ([]Known, error) {
	snaps, err := f.C.Collection("events").Where("simhash_bands", "array-contains-any", bands).Limit(50).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	var out []Known
	for _, s := range snaps {
		var k Known
		if err := s.DataTo(&k); err != nil {
			continue
		}
		k.EventID = s.Ref.ID
		out = append(out, k)
	}
	return out, nil
}

// Remember merges an alert job's dedupe fields into events/{id}, in the
// shape ingest's store writes (services/ingest/internal/store), with
// ingest_scope linkedin_alert so no board's closing pass touches it.
func (f FirestoreIndex) Remember(ctx context.Context, s Seen) error {
	_, err := f.C.Collection("events").Doc(s.EventID).Set(ctx, map[string]any{
		"kind": "job", "source": "linkedin_alert", "source_id": s.SourceID, "url": s.URL, "title": s.Title,
		"content_hash": s.ContentHash, "canonical_key": s.CanonicalKey, "lifecycle": "opened",
		"ingest_scope": "linkedin_alert", "simhash": s.SimHash, "simhash_bands": s.Bands,
		"company": map[string]any{"id": s.Company.ID, "name": s.Company.Name},
		"remote":  s.Remote, "ingest_at": s.At,
	}, firestore.MergeAll)
	return err
}
