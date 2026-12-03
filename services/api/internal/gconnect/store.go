package gconnect

import (
	"context"
	"sort"
	"sync"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// FirestoreStore keeps google_connections/{uid}__{id}.
type FirestoreStore struct{ C *firestore.Client }

func (f FirestoreStore) col() *firestore.CollectionRef { return f.C.Collection("google_connections") }

func docID(uid, id string) string { return uid + "__" + id }

func (f FirestoreStore) Put(ctx context.Context, r Record) error {
	_, err := f.col().Doc(docID(r.UID, r.ID)).Set(ctx, r)
	return err
}

func (f FirestoreStore) Get(ctx context.Context, uid, id string) (Record, error) {
	d, err := f.col().Doc(docID(uid, id)).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := d.DataTo(&r); err != nil {
		return Record{}, err
	}
	r.ID = id
	return r, nil
}

func (f FirestoreStore) List(ctx context.Context, uid string) ([]Record, error) {
	docs, err := f.col().Where("uid", "==", uid).Limit(20).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(docs))
	for _, d := range docs {
		var r Record
		if err := d.DataTo(&r); err != nil {
			return nil, err
		}
		r.ID = d.Ref.ID[len(uid)+2:]
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConnectedAt.Before(out[j].ConnectedAt) })
	return out, nil
}

func (f FirestoreStore) Delete(ctx context.Context, uid, id string) error {
	_, err := f.col().Doc(docID(uid, id)).Delete(ctx)
	return err
}

// MemStore is the in-memory Store for tests and local runs.
type MemStore struct {
	mu   sync.Mutex
	recs map[string]Record
}

func (m *MemStore) Put(_ context.Context, r Record) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.recs == nil {
		m.recs = map[string]Record{}
	}
	r.Sealed = append([]byte(nil), r.Sealed...)
	m.recs[docID(r.UID, r.ID)] = r
	return nil
}

func (m *MemStore) Get(_ context.Context, uid, id string) (Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.recs[docID(uid, id)]
	if !ok {
		return Record{}, ErrNotFound
	}
	return r, nil
}

func (m *MemStore) List(_ context.Context, uid string) ([]Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Record{}
	for _, r := range m.recs {
		if r.UID == uid {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ConnectedAt.Before(out[j].ConnectedAt) || (out[i].ConnectedAt.Equal(out[j].ConnectedAt) && out[i].ID < out[j].ID)
	})
	return out, nil
}

func (m *MemStore) Delete(_ context.Context, uid, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.recs, docID(uid, id))
	return nil
}
