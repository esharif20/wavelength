package signals

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Publisher publishes one Event on the signals topic.
type Publisher interface {
	Publish(ctx context.Context, data []byte) error
}

// Windows holds each company's State. Update runs fn on the current state
// and saves its result atomically; fn may run more than once.
type Windows interface {
	Update(ctx context.Context, companyID string, fn func(State) (State, error)) error
}

// Emitter publishes new signals and the hiring_soon Events they complete.
type Emitter struct {
	Pub     Publisher
	Windows Windows
	Now     func() time.Time
}

// Emit joins s into its company's window. A new signal is published as a
// signal Event, and when it completes the window a hiring_soon Event
// follows. Both are published inside the update, so a failed publish
// saves nothing and the next sighting tries again; ids are fixed by the
// evidence, so a repeat publish is the same Event.
func (e *Emitter) Emit(ctx context.Context, s Signal) (isNew, fired bool, err error) {
	now := e.Now()
	err = e.Windows.Update(ctx, s.Company.ID, func(st State) (State, error) {
		isNew, fired = false, false
		next, n, fire := Join(st, s.Entry(), now)
		if !n {
			return next, nil
		}
		if err := e.publish(ctx, s.Event(now)); err != nil {
			return st, err
		}
		isNew = true
		if fire != nil {
			if err := e.publish(ctx, HiringSoon(s.Company, fire, now)); err != nil {
				return st, err
			}
			fired = true
		}
		return next, nil
	})
	return isNew, fired, err
}

func (e *Emitter) publish(ctx context.Context, ev Event) error {
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return e.Pub.Publish(ctx, b)
}

// MemWindows is an in-memory Windows for tests and local runs.
type MemWindows struct {
	mu sync.Mutex
	M  map[string]State
}

func (m *MemWindows) Update(_ context.Context, id string, fn func(State) (State, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.M == nil {
		m.M = map[string]State{}
	}
	next, err := fn(m.M[id])
	if err != nil {
		return err
	}
	m.M[id] = next
	return nil
}
