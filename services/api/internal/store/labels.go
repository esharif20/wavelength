package store

import (
	"context"
	"sort"
	"time"
)

// Label is labels/{uid}__{event_id}: the owner's verdict on one job ("show
// anyway" on a hidden one, "wrong level", ...), the labelled set that
// eligibility and ranking are measured against (JR-69). Private to the
// owner and deleted with the profile.
type Label struct {
	UID       string    `firestore:"uid" json:"-"`
	EventID   string    `firestore:"event_id" json:"event_id"`
	Verdict   string    `firestore:"verdict" json:"verdict"`
	CreatedAt time.Time `firestore:"created_at" json:"created_at"`
}

// LabelID is {uid}__{event_id}: one label per job, the latest wins.
func LabelID(l Label) string { return l.UID + "__" + l.EventID }

func (f Firestore) PutLabel(ctx context.Context, l Label) error {
	_, err := f.C.Collection("labels").Doc(LabelID(l)).Set(ctx, l)
	return mapErr(err)
}

func (f Firestore) ListLabels(ctx context.Context, uid string) ([]Label, error) {
	docs, err := f.byUID("labels", uid).Documents(ctx).GetAll()
	if err != nil {
		return nil, mapErr(err)
	}
	out := make([]Label, 0, len(docs))
	for _, d := range docs {
		var l Label
		if err := d.DataTo(&l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

func (f Firestore) DeleteLabels(ctx context.Context, uid string) error {
	return f.deleteAll(ctx, f.byUID("labels", uid))
}

func (m *Mem) PutLabel(_ context.Context, l Label) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.labels == nil {
		m.labels = map[string]Label{}
	}
	m.labels[LabelID(l)] = l
	return nil
}

func (m *Mem) ListLabels(_ context.Context, uid string) ([]Label, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := []Label{}
	for _, l := range m.labels {
		if l.UID == uid {
			out = append(out, l)
		}
	}
	sort.Slice(out, func(i, k int) bool { return out[i].EventID < out[k].EventID })
	return out, nil
}

func (m *Mem) DeleteLabels(_ context.Context, uid string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	for id, l := range m.labels {
		if l.UID == uid {
			delete(m.labels, id)
		}
	}
	return nil
}
