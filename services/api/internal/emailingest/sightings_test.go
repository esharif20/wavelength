package emailingest

import (
	"bytes"
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

func TestAlertWritesSightingsHadFirstAndMissed(t *testing.T) {
	now := time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC)
	emailed := now.Add(-time.Hour)
	swept := emailed.Add(-(9*time.Hour + 38*time.Minute))
	board := Known{EventID: "board0000000001", Kind: "job", CanonicalKey: "greenhouse:northwind:77", Lifecycle: "opened",
		SimHash: "87e7e3ff92020758", Title: "Graduate Software Engineer", Source: "greenhouse",
		PublishedAt: "2026-12-02T20:00:00Z", FirstSeen: swept, IngestAt: now.Add(-time.Minute)}
	board.Company.Name = "Northwind"
	mem := store.NewMem()
	s := &Service{Index: index{board}, Events: &pub{}, Now: func() time.Time { return now }, Sightings: mem}
	if _, err := s.IngestAlert(context.Background(), Alert{UID: "alice", From: sender, At: emailed}, bytes.NewReader(fixture(t, "alert_table.html"))); err != nil {
		t.Fatal(err)
	}
	got := map[string]store.Sighting{}
	for _, sg := range mem.Sightings("alice") {
		got[sg.EventID] = sg
	}
	if len(got) != 2 {
		t.Fatalf("sightings %+v", got)
	}
	had := got["board0000000001"]
	if had.LeadS == nil || *had.LeadS != int64((9*time.Hour+38*time.Minute)/time.Second) || !had.BaselineAt.Equal(emailed) ||
		had.Source != "linkedin_alert" || had.OursSource != "greenhouse" || had.PostedAt != "2026-12-02T20:00:00Z" {
		t.Fatalf("had-first sighting %+v", had)
	}
	for id, sg := range got {
		if id != "board0000000001" && (sg.LeadS != nil || sg.OursFirst != nil || sg.Company == "" || sg.Title == "") {
			t.Fatalf("new alert job should be missed: %+v", sg)
		}
	}
	// The script retries: written once, unchanged.
	s.Now = func() time.Time { return now.Add(time.Hour) }
	if _, err := s.IngestAlert(context.Background(), Alert{UID: "alice", From: sender, At: emailed}, bytes.NewReader(fixture(t, "alert_table.html"))); err != nil {
		t.Fatal(err)
	}
	if n := len(mem.Sightings("alice")); n != 2 {
		t.Fatalf("retry wrote %d sightings", n)
	}
}

func TestSightingIgnoresAnAlertOnlyDoc(t *testing.T) {
	k := Known{Source: "linkedin_alert", IngestAt: time.Now()}
	if !k.ours().IsZero() {
		t.Fatal("an alert's own doc counted as ours")
	}
	k = Known{Source: "lever", IngestAt: time.Unix(100, 0)}
	if !k.ours().Equal(time.Unix(100, 0)) {
		t.Fatal("legacy board doc should fall back to ingest_at")
	}
}

func TestReadDate(t *testing.T) {
	want := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	for _, v := range []string{"2026-12-03T08:00:00Z", "Thu, 03 Dec 2026 08:00:00 +0000"} {
		if got := ReadDate(v); !got.Equal(want) {
			t.Errorf("%q -> %v", v, got)
		}
	}
	if !ReadDate("yesterday").IsZero() {
		t.Error("junk date parsed")
	}
	h := http.Header{}
	h.Set(DateHeader, "2026-12-03T08:00:00Z")
	if !ReadDate(h.Get(DateHeader)).Equal(want) {
		t.Error("header")
	}
}
