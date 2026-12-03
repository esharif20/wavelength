package signals

import (
	"sort"
	"time"
)

// Window is how long a signal counts towards "likely hiring soon".
const Window = 30 * 24 * time.Hour

// MinTypes is how many distinct signal types must line up in the window.
const MinTypes = 2

// Entry is a signal as the window keeps it.
type Entry struct {
	EventID     string    `firestore:"event_id" json:"event_id"`
	Type        string    `firestore:"type" json:"type"`
	Source      string    `firestore:"source" json:"source"`
	EvidenceURL string    `firestore:"evidence_url" json:"evidence_url"`
	Title       string    `firestore:"title" json:"title"`
	At          time.Time `firestore:"at" json:"at"`
}

func (s Signal) Entry() Entry {
	return Entry{EventID: s.EventID(), Type: s.Type, Source: s.Source, EvidenceURL: s.EvidenceURL, Title: s.Title, At: s.At.UTC()}
}

// State is company_signals/{company id}: the signals in the window and
// when the company last got a hiring_soon Event.
type State struct {
	Entries        []Entry   `firestore:"entries" json:"entries"`
	LastHiringSoon time.Time `firestore:"last_hiring_soon" json:"last_hiring_soon"`
}

// Join adds e to st at now. It reports whether e was new (not seen
// before, and not already outside the window) and, when the window now
// holds MinTypes distinct types and the company has had no hiring_soon in
// the last Window, the signals to list in one: the latest of each type,
// oldest first. Old evidence (a 2012 YC batch) never joins.
func Join(st State, e Entry, now time.Time) (next State, isNew bool, fire []Entry) {
	cut := now.Add(-Window)
	kept := st.Entries[:0:0]
	for _, x := range st.Entries {
		if !x.At.Before(cut) {
			kept = append(kept, x)
		}
	}
	next = State{Entries: kept, LastHiringSoon: st.LastHiringSoon}
	if e.At.Before(cut) || e.At.After(now.Add(time.Hour)) {
		return next, false, nil
	}
	for _, x := range kept {
		if x.EventID == e.EventID {
			return next, false, nil
		}
	}
	next.Entries = append(next.Entries, e)
	if !next.LastHiringSoon.IsZero() && now.Sub(next.LastHiringSoon) < Window {
		return next, true, nil
	}
	latest := map[string]Entry{}
	for _, x := range next.Entries {
		if l, ok := latest[x.Type]; !ok || x.At.After(l.At) {
			latest[x.Type] = x
		}
	}
	if len(latest) < MinTypes {
		return next, true, nil
	}
	for _, x := range latest {
		fire = append(fire, x)
	}
	sort.Slice(fire, func(i, k int) bool {
		if !fire[i].At.Equal(fire[k].At) {
			return fire[i].At.Before(fire[k].At)
		}
		return fire[i].Type < fire[k].Type
	})
	next.LastHiringSoon = now
	return next, true, fire
}
