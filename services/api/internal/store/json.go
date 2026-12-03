package store

import (
	"encoding/json"
	"time"
)

// Firestore reads an empty array back as nil, and Go encodes a nil slice or
// map as null. The web maps over these fields, so a null blanked /jobs for
// the owner (own_spokes, route.calls). Lists and maps go out as [] and {}.

func (p Profile) MarshalJSON() ([]byte, error) {
	type plain Profile // no methods: avoids recursion
	q := plain(p)
	q.Skills = orEmpty(q.Skills)
	q.Locations = orEmpty(q.Locations)
	q.Bullets = orEmpty(q.Bullets)
	q.OwnSpokes = orEmpty(q.OwnSpokes)
	if q.Weights == nil {
		q.Weights = map[string]float64{}
	}
	// The calendar's status, never its token (JR-69); the fetch time is
	// left out until a calendar app first reads the feed (no nulls).
	return json.Marshal(struct {
		plain
		Rules                 any        `json:"rules,omitempty"`
		CalendarActive        bool       `json:"calendar_active"`
		CalendarLastFetchedAt *time.Time `json:"calendar_last_fetched_at,omitempty"`
	}{q, sendRules(p.Rules), p.CalendarTokenHash != "", p.CalendarFetchedAt})
}

func (r Route) MarshalJSON() ([]byte, error) {
	type plain Route
	q := plain(r)
	q.Shards = orEmpty(q.Shards)
	q.Calls = orEmpty(q.Calls)
	return json.Marshal(q)
}

func (c Call) MarshalJSON() ([]byte, error) {
	type plain Call
	q := plain(c)
	q.Shards = orEmpty(q.Shards)
	return json.Marshal(q)
}

// normalize fills the delivery's maps after a read. Delivery has no
// MarshalJSON of its own: core.InboxItem embeds it, and a promoted method
// would drop the item's own fields.
func (d *Delivery) normalize() {
	if d.Contributions == nil {
		d.Contributions = map[string]float64{}
	}
}

func orEmpty[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

// apiRules is Rules as the api sends it: fields and role_types as [] when
// empty (their tags omit them). Rules itself keeps its encoding, because
// it is also the index row the matchers read.
type apiRules struct {
	*Rules
	Fields    []string `json:"fields"`
	RoleTypes []string `json:"role_types"`
}

func sendRules(r *Rules) any {
	if r == nil {
		return nil
	}
	return apiRules{r, orEmpty(r.Fields), orEmpty(r.RoleTypes)}
}

// FillStats sends by_role_type as {} when empty.
func (s FillStats) MarshalJSON() ([]byte, error) {
	type plain FillStats
	m := s.ByRoleType
	if m == nil {
		m = map[string]int{}
	}
	return json.Marshal(struct {
		plain
		ByRoleType map[string]int `json:"by_role_type"`
	}{plain(s), m})
}
