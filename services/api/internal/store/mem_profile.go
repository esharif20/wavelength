package store

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

func (m *Mem) ProfileByCalendarToken(_ context.Context, hash string) (Profile, error) {
	return m.profileBy(func(p Profile) string { return p.CalendarTokenHash }, hash)
}

func (m *Mem) ProfileByEmailIngestToken(_ context.Context, hash string) (Profile, error) {
	return m.profileBy(func(p Profile) string {
		for _, h := range p.EmailIngestTokenHashes {
			if h == hash {
				return h
			}
		}
		return p.EmailIngestTokenHash
	}, hash)
}

func (m *Mem) ProfilesByEmailAddress(_ context.Context, address string) ([]Profile, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []Profile
	for uid, p := range m.profs {
		for _, a := range p.EmailIngestAddresses {
			if address != "" && a == address && len(out) < 2 {
				q := cp(p)
				q.UID = uid
				out = append(out, q)
			}
		}
	}
	return out, nil
}

func (m *Mem) ClaimEmailAddress(_ context.Context, address, uid string, at time.Time) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.addrs == nil {
		m.addrs = map[string]EmailClaim{}
	}
	if c, ok := m.addrs[address]; ok {
		if c.UID != uid {
			return ErrExists
		}
		return nil
	}
	m.addrs[address] = EmailClaim{UID: uid, At: at}
	return nil
}

func (m *Mem) ReleaseEmailAddress(_ context.Context, address, uid string) error {
	defer m.lock()()
	if m.ReleaseFails > 0 {
		m.ReleaseFails--
		return errors.New("store: release failed (test)")
	}
	if m.addrs[address].UID == uid {
		delete(m.addrs, address)
	}
	return nil
}

func (m *Mem) EmailAddressOwner(ctx context.Context, address string) (string, error) {
	c, err := m.EmailAddressClaim(ctx, address)
	return c.UID, err
}

func (m *Mem) EmailAddressClaim(_ context.Context, address string) (EmailClaim, error) {
	defer m.lock()()
	if c, ok := m.addrs[address]; ok {
		return c, nil
	}
	return EmailClaim{}, ErrNotFound
}

func (m *Mem) ProfilesWithEmailAccounts(_ context.Context) ([]Profile, error) {
	defer m.lock()()
	var out []Profile
	for uid, p := range m.profs {
		if len(p.EmailAccounts) > 0 {
			q := cp(p)
			q.UID = uid
			out = append(out, q)
		}
	}
	return out, nil
}

func (m *Mem) AlertOwners(_ context.Context) ([]Profile, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []Profile
	for uid, p := range m.profs {
		if p.EmailIngestTokenHash != "" || p.EmailIngestOn {
			p = cp(p)
			p.UID = uid
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out, nil
}

func (m *Mem) profileBy(field func(Profile) string, hash string) (Profile, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Profile{}, m.Fail
	}
	for uid, p := range m.profs {
		if hash != "" && field(p) == hash {
			p = cp(p)
			p.UID = uid
			return p, nil
		}
	}
	return Profile{}, ErrNotFound
}

func (m *Mem) GetProfile(_ context.Context, uid string) (Profile, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Profile{}, m.Fail
	}
	p, ok := m.profs[uid]
	if !ok {
		return Profile{}, ErrNotFound
	}
	p = cp(p)
	p.UID = uid
	return p, nil
}

func (m *Mem) PutProfile(_ context.Context, p Profile) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	m.profs[p.UID] = cp(p)
	return nil
}

func (m *Mem) DeleteProfile(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	delete(m.profs, uid)
	return nil
}

func (m *Mem) ListInactiveProfiles(_ context.Context, before time.Time) ([]string, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	var out []string
	for uid, p := range m.profs {
		if p.LastActiveAt.Before(before) {
			out = append(out, uid)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *Mem) GetApplication(_ context.Context, id string) (Application, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Application{}, m.Fail
	}
	a, ok := m.apps[id]
	if !ok {
		return Application{}, ErrNotFound
	}
	a = cp(a)
	a.ID = id
	return a, nil
}

func (m *Mem) PutApplication(_ context.Context, a Application) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	m.apps[a.ID] = cp(a)
	return nil
}

func (m *Mem) ListApplications(_ context.Context, uid string) ([]Application, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Application{}
	for id, a := range m.apps {
		if strings.HasPrefix(id, uid+"__") {
			a = cp(a)
			a.ID = id
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (m *Mem) DeleteApplications(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id := range m.apps {
		if strings.HasPrefix(id, uid+"__") {
			delete(m.apps, id)
		}
	}
	return nil
}

func (m *Mem) CreateTailoring(_ context.Context, t Tailoring) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if _, ok := m.tails[t.ID]; ok {
		return ErrExists
	}
	m.tails[t.ID] = cp(t)
	return nil
}

func (m *Mem) GetTailoring(_ context.Context, id string) (Tailoring, error) {
	defer m.lock()()
	if m.Fail != nil {
		return Tailoring{}, m.Fail
	}
	t, ok := m.tails[id]
	if !ok {
		return Tailoring{}, ErrNotFound
	}
	t = cp(t)
	t.ID = id
	return t, nil
}

func (m *Mem) ClaimTailoringHeal(_ context.Context, id string, at time.Time) (bool, error) {
	defer m.lock()()
	if m.Fail != nil {
		return false, m.Fail
	}
	t, ok := m.tails[id]
	if !ok || t.HealAttemptedAt != nil {
		return false, nil
	}
	t.HealAttemptedAt = &at
	m.tails[id] = t
	return true, nil
}

func (m *Mem) SetCover(_ context.Context, uid, eventID string, note CoverNote) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	id := UserDocID(uid, eventID)
	t := m.tails[id]
	t.UID, t.EventID = uid, eventID
	n := cp(note)
	t.Cover = &n
	m.tails[id] = t
	return nil
}

func (m *Mem) DeleteTailorings(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id := range m.tails {
		if strings.HasPrefix(id, uid+"__") {
			delete(m.tails, id)
		}
	}
	return nil
}

// Counts reports how many documents of each collection mention uid (tests:
// the profile cascade must leave zero).
func (m *Mem) Counts(uid string) map[string]int {
	defer m.lock()()
	c := map[string]int{}
	if _, ok := m.profs[uid]; ok {
		c["profiles"]++
	}
	for _, s := range m.subs {
		if s.OwnerUID == uid {
			c["subscriptions"]++
		}
	}
	for _, d := range m.dels {
		if d.OwnerUID == uid {
			c["deliveries"]++
		}
	}
	for id := range m.apps {
		if strings.HasPrefix(id, uid+"__") {
			c["applications"]++
		}
	}
	for id := range m.tails {
		if strings.HasPrefix(id, uid+"__") {
			c["tailorings"]++
		}
	}
	return c
}

func (m *Mem) ListDeliveriesSince(_ context.Context, subID, since string) ([]Delivery, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Delivery{}
	for _, d := range m.dels {
		if d.SubID == subID && d.Hops.Delivered >= since {
			out = append(out, cp(d))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Hops.Delivered > out[j].Hops.Delivered })
	return out, nil
}

func (m *Mem) CloseEvent(_ context.Context, eventID string, at time.Time) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id, d := range m.dels {
		if d.EventID == eventID && d.ClosedAt == nil {
			d.ClosedAt = &at
			m.dels[id] = d
		}
	}
	for id, a := range m.apps {
		if a.EventID == eventID && a.ClosedAt == nil {
			a.ClosedAt = &at
			m.apps[id] = a
		}
	}
	return nil
}

func (m *Mem) ReopenEvent(_ context.Context, eventID string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id, d := range m.dels {
		if d.EventID == eventID && d.ClosedAt != nil {
			d.ClosedAt = nil
			m.dels[id] = d
		}
	}
	for id, a := range m.apps {
		if a.EventID == eventID && a.ClosedAt != nil {
			a.ClosedAt = nil
			m.apps[id] = a
		}
	}
	return nil
}

func (m *Mem) RefreshEvent(_ context.Context, eventID, publishedAt, company string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id, d := range m.dels {
		if d.EventID == eventID {
			d.Event.PublishedAt = publishedAt
			if company != "" {
				d.Event.Company = company
			}
			m.dels[id] = d
		}
	}
	return nil
}

func (m *Mem) TouchProfile(_ context.Context, uid string, at time.Time) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	p, ok := m.profs[uid]
	if !ok {
		return ErrNotFound
	}
	p.LastActiveAt = at
	m.profs[uid] = p
	return nil
}

// PutCompany is a test helper: ingest owns companies/{id}; the api only
// edits watched_by.
func (m *Mem) PutCompany(id string) {
	defer m.lock()()
	if m.companies[id] == nil {
		m.companies[id] = map[string]bool{}
	}
}

// Watchers is a test helper.
func (m *Mem) Watchers(id string) []string {
	defer m.lock()()
	var out []string
	for uid := range m.companies[id] {
		out = append(out, uid)
	}
	sort.Strings(out)
	return out
}

func (m *Mem) WatchCompany(_ context.Context, companyID, name, uid string, on bool) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	w, ok := m.companies[companyID]
	switch {
	case !ok && !on:
		return nil
	case !ok && name == "":
		return ErrNotFound
	case !ok:
		w = map[string]bool{}
		m.companies[companyID] = w
		m.companyNames[companyID] = name
	}
	if on {
		w[uid] = true
	} else {
		delete(w, uid)
	}
	return nil
}

func (m *Mem) RegisterBoard(_ context.Context, companyID, name, atsType, slug string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.companies[companyID] == nil {
		m.companies[companyID] = map[string]bool{}
	}
	if m.companyNames[companyID] == "" {
		m.companyNames[companyID] = name
	}
	if m.Boards == nil {
		m.Boards = map[string]string{}
	}
	if m.Boards[companyID] == "" {
		m.Boards[companyID] = atsType + ":" + slug
	}
	return nil
}

func (m *Mem) UnwatchAll(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for _, w := range m.companies {
		delete(w, uid)
	}
	return nil
}

func (m *Mem) WatchedCompanies(_ context.Context, uid string) ([]string, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []string{}
	for id, w := range m.companies {
		if w[uid] {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m *Mem) PutDevice(_ context.Context, uid, token string, _ time.Time) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.devices[uid] == nil {
		m.devices[uid] = map[string]string{}
	}
	m.devices[uid][DeviceID(token)] = token
	return nil
}

func (m *Mem) ListDevices(_ context.Context, uid string) ([]string, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []string{}
	for _, t := range m.devices[uid] {
		out = append(out, t)
	}
	sort.Strings(out)
	return out, nil
}

func (m *Mem) DeleteDevice(_ context.Context, uid, token string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	delete(m.devices[uid], DeviceID(token))
	return nil
}

func (m *Mem) DeleteDevices(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	delete(m.devices, uid)
	return nil
}

func (m *Mem) CreatePushMarker(_ context.Context, uid, key string, _ time.Time) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if p, ok := m.profs[uid]; !ok || p.Status == ProfileDeleting {
		return ErrNotFound
	}
	if m.markers[uid+"__"+key] {
		return ErrExists
	}
	m.markers[uid+"__"+key] = true
	return nil
}

func (m *Mem) DeletePushMarkers(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for k := range m.markers {
		if strings.HasPrefix(k, uid+"__") {
			delete(m.markers, k)
		}
	}
	return nil
}

// Counts of devices and markers, for cascade tests.
func (m *Mem) PushState(uid string) (devices, markers int) {
	defer m.lock()()
	for k := range m.markers {
		if strings.HasPrefix(k, uid+"__") {
			markers++
		}
	}
	return len(m.devices[uid]), markers
}

func (m *Mem) ListApplicationsInState(_ context.Context, state string) ([]Application, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Application{}
	for id, a := range m.apps {
		if a.State == state {
			a = cp(a)
			a.ID = id
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].ID < out[k].ID })
	return out, nil
}

func (m *Mem) CompanyOnOwnersJob(_ context.Context, uid, subID, companyID string) (string, error) {
	defer m.lock()()
	if m.Fail != nil {
		return "", m.Fail
	}
	for _, a := range m.apps {
		if a.UID == uid && a.Event.CompanyID == companyID {
			return a.Event.Company, nil
		}
	}
	for _, d := range m.dels {
		if subID != "" && d.SubID == subID && d.Event.CompanyID == companyID {
			return d.Event.Company, nil
		}
	}
	return "", ErrNotFound
}

// CompanyName is the name a watch created a company with (tests).
func (m *Mem) CompanyName(id string) string {
	defer m.lock()()
	return m.companyNames[id]
}
