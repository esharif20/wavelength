package store

import (
	"bytes"
	"context"
	"encoding/gob"
	"sort"
	"sync"
	"time"
)

// Mem is an in-memory Store for tests. Values are deep-copied through gob
// (which ignores json tags, so json:"-" fields survive) so callers cannot
// mutate stored state.
type Mem struct {
	mu    sync.Mutex
	users map[string]User
	subs  map[string]Subscription
	dels  map[string]Delivery
	evs   map[string]Event
	runs  map[string]Run
	profs map[string]Profile
	// evidence is profile_evidence: uid -> answer id -> answer (cover v5).
	evidence map[string]map[string]EvidenceAnswer
	// addrs is email_addresses: Gmail address -> the uid that claimed it.
	addrs map[string]EmailClaim
	// ReleaseFails makes the next n ReleaseEmailAddress calls fail (tests).
	ReleaseFails int
	apps         map[string]Application
	// companies maps company id to the uids watching it.
	companies    map[string]map[string]bool
	devices      map[string]map[string]string // uid -> device id -> token
	companyNames map[string]string
	// Boards maps company id to "type:slug" registered by RegisterBoard.
	Boards  map[string]string
	markers map[string]bool
	tails   map[string]Tailoring
	sights  map[string]Sighting
	labels  map[string]Label
	ingest  map[string][2]string // events/{id}: url, lifecycle
	seen    map[string]EventSeen
	// Fail, if set, is returned by every call (to test transient errors).
	Fail error
}

func NewMem() *Mem {
	return &Mem{users: map[string]User{}, subs: map[string]Subscription{}, dels: map[string]Delivery{}, evs: map[string]Event{}, runs: map[string]Run{},
		profs: map[string]Profile{}, apps: map[string]Application{}, companies: map[string]map[string]bool{}, devices: map[string]map[string]string{}, companyNames: map[string]string{}, markers: map[string]bool{}, tails: map[string]Tailoring{}}
}

func cp[T any](v T) T {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		panic(err)
	}
	var out T
	if err := gob.NewDecoder(&buf).Decode(&out); err != nil {
		panic(err)
	}
	return out
}

func (m *Mem) lock() func() { m.mu.Lock(); return m.mu.Unlock }

func (m *Mem) GetUser(_ context.Context, uid string) (User, error) {
	defer m.lock()()
	if m.Fail != nil {
		return User{}, m.Fail
	}
	u, ok := m.users[uid]
	if !ok {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *Mem) PutUser(_ context.Context, uid string, u User) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	m.users[uid] = u
	return nil
}

func (m *Mem) CreateSubscription(_ context.Context, s Subscription) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if _, ok := m.subs[s.ID]; ok {
		return ErrExists
	}
	m.subs[s.ID] = cp(s)
	return nil
}

func (m *Mem) GetSubscription(_ context.Context, id string) (Subscription, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Subscription{}, m.Fail
	}
	s, ok := m.subs[id]
	if !ok {
		return Subscription{}, ErrNotFound
	}
	return cp(s), nil
}

func (m *Mem) ListSubscriptions(_ context.Context, owner string) ([]Subscription, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Subscription{}
	for _, s := range m.subs {
		if s.OwnerUID == owner {
			out = append(out, cp(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out, nil
}

func (m *Mem) ListSubscriptionsByKind(_ context.Context, kind string) ([]Subscription, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Subscription{}
	for _, s := range m.subs {
		if s.Kind == kind {
			out = append(out, cp(s))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Mem) UpdateSubscription(_ context.Context, s Subscription) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if _, ok := m.subs[s.ID]; !ok {
		return ErrNotFound
	}
	m.subs[s.ID] = cp(s)
	return nil
}

func (m *Mem) DeleteSubscription(_ context.Context, id string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	delete(m.subs, id)
	return nil
}

func (m *Mem) CreateDelivery(_ context.Context, d Delivery) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if _, ok := m.dels[d.ID]; ok {
		return ErrExists
	}
	m.dels[d.ID] = cp(d)
	return nil
}

func (m *Mem) RefreshDelivery(_ context.Context, d Delivery) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	old, ok := m.dels[d.ID]
	if !ok {
		return ErrNotFound
	}
	old.Score, old.Threshold, old.Contributions, old.BelowBar = d.Score, d.Threshold, d.Contributions, d.BelowBar
	old.IndexVersion, old.Route, old.Hops, old.Event = d.IndexVersion, d.Route, d.Hops, d.Event
	m.dels[d.ID] = cp(old)
	return nil
}

func (m *Mem) GetDelivery(_ context.Context, id string) (Delivery, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Delivery{}, m.Fail
	}
	d, ok := m.dels[id]
	if !ok {
		return Delivery{}, ErrNotFound
	}
	return cp(d), nil
}

func (m *Mem) ListDeliveries(_ context.Context, subID string, limit int) ([]Delivery, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Delivery{}
	for _, d := range m.dels {
		if d.SubID == subID {
			out = append(out, cp(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hops.Delivered > out[j].Hops.Delivered })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Mem) SetFeedback(_ context.Context, id string, v int) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	d, ok := m.dels[id]
	if !ok {
		return ErrNotFound
	}
	d.Feedback = &v
	m.dels[id] = d
	return nil
}

func (m *Mem) SetRequirementFit(_ context.Context, id string, fit []RequirementFit) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	d, ok := m.dels[id]
	if !ok {
		return ErrNotFound
	}
	d.RequirementFit = append([]RequirementFit(nil), fit...)
	m.dels[id] = d
	return nil
}

func (m *Mem) DeleteDeliveries(_ context.Context, subID, owner string) (int, error) {
	defer m.lock()()
	if m.Fail != nil {
		return 0, m.Fail
	}
	n := 0
	for id, d := range m.dels {
		if d.SubID == subID && (owner == "" || d.OwnerUID == owner) {
			delete(m.dels, id)
			n++
		}
	}
	return n, nil
}

func (m *Mem) PutEvent(_ context.Context, e Event) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	m.evs[e.ID] = cp(e)
	return nil
}

func (m *Mem) EventHops(_ context.Context, ids []string) (map[string]Hops, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := map[string]Hops{}
	for _, id := range ids {
		if e, ok := m.evs[id]; ok && e.Hops != (Hops{}) {
			out[id] = e.Hops
		}
	}
	return out, nil
}

func (m *Mem) ListEvents(_ context.Context, since time.Time) ([]Event, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []Event
	for _, e := range m.evs {
		if !e.PublishedAt.Before(since) {
			out = append(out, cp(e))
		}
	}
	return out, nil
}

func (m *Mem) CreateRun(_ context.Context, r Run) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if _, ok := m.runs[r.ID]; ok {
		return ErrExists
	}
	m.runs[r.ID] = cp(r)
	return nil
}

func (m *Mem) GetRun(_ context.Context, id string) (Run, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Run{}, m.Fail
	}
	r, ok := m.runs[id]
	if !ok {
		return Run{}, ErrNotFound
	}
	return cp(r), nil
}

func (m *Mem) ListRuns(_ context.Context, limit int) ([]Run, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Run{}
	for _, r := range m.runs {
		out = append(out, cp(r))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.After(out[j].StartedAt) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Mem) PutRun(_ context.Context, r Run) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	m.runs[r.ID] = cp(r)
	return nil
}
