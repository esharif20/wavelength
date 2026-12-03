package discover

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/esharif20/wavelength/services/ingest/internal/fetch"
)

// fixtures answers like the public APIs: a body for known URLs, 404 otherwise.
type fixtures struct {
	bodies map[string]string
	asked  []string
}

func (f *fixtures) Get(_ context.Context, u string, _ fetch.Validators) (*fetch.Response, error) {
	f.asked = append(f.asked, u)
	b, ok := f.bodies[u]
	if !ok {
		return nil, fmt.Errorf("GET %s: 404", u)
	}
	return &fetch.Response{Body: io.NopCloser(strings.NewReader(b))}, nil
}

const (
	gh    = "https://boards-api.greenhouse.io/v1/boards/"
	lever = "https://api.lever.co/v0/postings/"
	ashby = "https://api.ashbyhq.com/posting-api/job-board/"
	// Lever's and Ashby's APIs don't name the company; their hosted board pages do.
	leverPage = "https://jobs.lever.co/"
	ashbyPage = "https://jobs.ashbyhq.com/"
	workable  = "https://apply.workable.com/api/v1/widget/accounts/"
)

type memStore struct {
	targets []Target
	boards  map[string]Board
	probes  map[string]time.Time
}

func (m *memStore) Targets(context.Context) ([]Target, error) { return m.targets, nil }
func (m *memStore) Known(_ context.Context, id string) (bool, time.Time, error) {
	_, has := m.boards[id]
	return has, m.probes[id], nil
}
func (m *memStore) Probed(_ context.Context, t Target, _ *Board, at time.Time) error {
	m.probes[t.ID] = at
	return nil
}
func (m *memStore) Follow(_ context.Context, t Target, b Board, _ time.Time) error {
	m.boards[t.ID] = b
	return nil
}

func TestSlugs(t *testing.T) {
	if got := Slugs("Acme Robotics Ltd."); !reflect.DeepEqual(got, []string{"acmerobotics", "acme-robotics"}) {
		t.Fatal(got)
	}
	if got := Slugs("Monzo"); !reflect.DeepEqual(got, []string{"monzo"}) {
		t.Fatal(got)
	}
	if Slugs("  ") != nil {
		t.Fatal("blank name has slugs")
	}
}

func TestLearnFollowsOnlyBoardsWhoseIdentityMatches(t *testing.T) {
	f := &fixtures{bodies: map[string]string{
		gh + "northwind":                 `{"name":"Northwind","content":"..."}`,
		gh + "acme":                      `{"name":"Acme Bank"}`, // another company's board
		lever + "acme?mode=json":         `[]`,
		ashby + "acme":                   `{"apiVersion":"1","jobs":[{"id":"a1"}]}`,
		ashbyPage + "acme":               `<html><head><title>Acme Jobs</title></head></html>`,
		lever + "brightlabs?mode=json":   `[{"id":"l1","text":"Graduate Engineer"}]`,
		leverPage + "brightlabs":         `<title>Bright Labs</title>`,
		ashby + "otherco":                `{"jobs":[{"id":"o1"}]}`,
		ashbyPage + "otherco":            `<title>Otherco Bank Jobs</title>`, // a different company under the slug
		ashby + "emptyco":                `{"jobs":[]}`,
		gh + "broken":                    `<html>not json</html>`,
		lever + "acmerobotics?mode=json": `[{"id":"x"}]`,
		gh + "acme-robotics":             `{"name":"Acme Robotics"}`,
	}}
	st := &memStore{boards: map[string]Board{"known": {Type: "lever", Slug: "known"}}, probes: map[string]time.Time{}}
	st.targets = []Target{
		{ID: "northwind", Name: "Northwind Ltd"},
		{ID: "acme", Name: "Acme"},
		{ID: "brightlabs", Name: "Bright Labs"},
		{ID: "emptyco", Name: "EmptyCo"},
		{ID: "broken", Name: "Broken"},
		{ID: "acmerobotics", Name: "Acme Robotics"},
		{ID: "known", Name: "Known"},
		{ID: "otherco", Name: "Otherco"},
	}
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	l := &Learner{Store: st, Prober: Prober{Get: f}, Now: func() time.Time { return now }}
	rep, err := l.Run(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Board{
		"northwind":    {Type: "greenhouse", Slug: "northwind"},
		"acme":         {Type: "ashby", Slug: "acme"},
		"brightlabs":   {Type: "lever", Slug: "brightlabs"},
		"acmerobotics": {Type: "greenhouse", Slug: "acme-robotics"},
	}
	if !reflect.DeepEqual(rep.Learned, want) {
		t.Fatalf("learned %+v", rep.Learned)
	}
	if !reflect.DeepEqual(rep.NotFound, []string{"emptyco", "broken", "otherco"}) || rep.Skipped != 1 || rep.Probed != 7 {
		t.Fatalf("report %+v", rep)
	}
	for _, u := range f.asked {
		if !strings.HasPrefix(u, gh) && !strings.HasPrefix(u, lever) && !strings.HasPrefix(u, ashby) &&
			!strings.HasPrefix(u, leverPage) && !strings.HasPrefix(u, ashbyPage) && !strings.HasPrefix(u, workable) {
			t.Fatalf("asked a non-public API: %s", u)
		}
	}

	// A miss waits Retry before the next probe; a named Follow probes now.
	f.asked = nil
	l.Now = func() time.Time { return now.Add(time.Hour) }
	rep, _ = l.Run(context.Background(), nil)
	if rep.Probed != 0 || len(f.asked) != 0 {
		t.Fatalf("re-probed within Retry: %+v %v", rep, f.asked)
	}
	rep, _ = l.Run(context.Background(), []Target{{ID: "emptyco", Name: "EmptyCo"}})
	if rep.Probed != 1 {
		t.Fatalf("named probe skipped: %+v", rep)
	}
}
