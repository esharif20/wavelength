package store

import (
	"context"
	"errors"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// EvidenceAnswer is one answer to a gap question (cover v5): what the owner says they did for a requirement the CV
// does not show, and optionally which CV section it belongs to. It is the owner's data: never logged.
type EvidenceAnswer struct {
	Text        string    `firestore:"text" json:"text"`
	Requirement string    `firestore:"requirement" json:"requirement"`
	Section     string    `firestore:"section,omitempty" json:"section,omitempty"`
	CreatedAt   time.Time `firestore:"created_at" json:"created_at"`
}

// EvidenceStore keeps profile_evidence/{uid}: a map of answer id to answer. Its own doc, not a profile field, because
// PutProfile replaces the whole profile doc and would wipe it.
type EvidenceStore interface {
	GetEvidence(ctx context.Context, uid string) (map[string]EvidenceAnswer, error)
	PutEvidence(ctx context.Context, uid, id string, a EvidenceAnswer) error
	// DeleteEvidence removes one answer; an id of "" removes the doc. A missing doc or id is not an error.
	DeleteEvidence(ctx context.Context, uid, id string) error
}

func (f Firestore) evidence(uid string) *firestore.DocumentRef {
	return f.C.Collection("profile_evidence").Doc(uid)
}

func (f Firestore) GetEvidence(ctx context.Context, uid string) (map[string]EvidenceAnswer, error) {
	snap, err := f.evidence(uid).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return map[string]EvidenceAnswer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var doc struct {
		Answers map[string]EvidenceAnswer `firestore:"answers"`
	}
	if err := snap.DataTo(&doc); err != nil {
		return nil, err
	}
	if doc.Answers == nil {
		doc.Answers = map[string]EvidenceAnswer{}
	}
	return doc.Answers, nil
}

func (f Firestore) PutEvidence(ctx context.Context, uid, id string, a EvidenceAnswer) error {
	// MergeAll on the nested map: the other answers stay as they are.
	_, err := f.evidence(uid).Set(ctx, map[string]any{"answers": map[string]any{id: map[string]any{
		"text": a.Text, "requirement": a.Requirement, "section": a.Section, "created_at": a.CreatedAt,
	}}}, firestore.MergeAll)
	return err
}

func (f Firestore) DeleteEvidence(ctx context.Context, uid, id string) error {
	if id == "" {
		_, err := f.evidence(uid).Delete(ctx)
		return mapErrOK(err)
	}
	_, err := f.evidence(uid).Update(ctx, []firestore.Update{{FieldPath: firestore.FieldPath{"answers", id}, Value: firestore.Delete}})
	return mapErrOK(err)
}

// mapErrOK treats a missing doc as done: deleting what is not there succeeded.
func mapErrOK(err error) error {
	if err = mapErr(err); errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

func (m *Mem) GetEvidence(_ context.Context, uid string) (map[string]EvidenceAnswer, error) {
	defer m.lock()()
	if m.Fail != nil {
		return nil, m.Fail
	}
	out := map[string]EvidenceAnswer{}
	for k, v := range m.evidence[uid] {
		out[k] = v
	}
	return out, nil
}

func (m *Mem) PutEvidence(_ context.Context, uid, id string, a EvidenceAnswer) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if m.evidence == nil {
		m.evidence = map[string]map[string]EvidenceAnswer{}
	}
	if m.evidence[uid] == nil {
		m.evidence[uid] = map[string]EvidenceAnswer{}
	}
	m.evidence[uid][id] = a
	return nil
}

func (m *Mem) DeleteEvidence(_ context.Context, uid, id string) error {
	defer m.lock()()
	if m.Fail != nil {
		return m.Fail
	}
	if id == "" {
		delete(m.evidence, uid)
	} else {
		delete(m.evidence[uid], id)
	}
	return nil
}
