package pipeline

import (
	"context"
	"slices"
	"sync"
)

// MemStore is an in-memory Store for tests and local runs without Firestore.
type MemStore struct {
	mu   sync.Mutex
	Docs map[string]Stored
}

func NewMemStore() *MemStore { return &MemStore{Docs: map[string]Stored{}} }

func (m *MemStore) InScope(_ context.Context, scope string) ([]Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Stored
	for _, s := range m.Docs {
		if s.Scope == scope {
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *MemStore) Get(_ context.Context, ids []string) (map[string]Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Stored{}
	for _, id := range ids {
		if s, ok := m.Docs[id]; ok {
			out[id] = s
		}
	}
	return out, nil
}

func (m *MemStore) SharingBand(_ context.Context, bands []string) ([]Stored, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Stored
	for _, s := range m.Docs {
		for _, b := range bands {
			if slices.Contains(s.Bands, b) {
				out = append(out, s)
				break
			}
		}
	}
	return out, nil
}

func (m *MemStore) Put(_ context.Context, s Stored) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Docs[s.EventID] = s
	return nil
}
