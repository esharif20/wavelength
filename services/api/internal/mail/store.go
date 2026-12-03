package mail

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/firestore"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// Record is mail_events/{id}: what one recruiting email became. It holds
// the extracted fields, the Gmail message id and one quoted sentence;
// never the text or the subject.
type Record struct {
	ID            string         `firestore:"-" json:"id"`
	UID           string         `firestore:"uid" json:"-"`
	AccountID     string         `firestore:"account_id" json:"account_id"`
	MessageID     string         `firestore:"message_id" json:"-"`
	SenderDomain  string         `firestore:"sender_domain" json:"sender_domain"`
	Verdict       Verdict        `firestore:"verdict" json:"verdict"`
	Note          store.MailNote `firestore:"note" json:"note"`
	ApplicationID string         `firestore:"application_id,omitempty" json:"application_id"`
	// Candidates are the applications an ambiguous mail could be about;
	// confirming names one of them.
	Candidates []string `firestore:"candidates,omitempty" json:"-"`
	// Status: applied (changed an application), noted (a note at the
	// state it has), proposal, confirmed, dismissed, ignored, read (the
	// model answered; not yet applied), unsettled (the model budget was
	// spent or the model failed; the script sends it again).
	Status string `firestore:"status" json:"status"`
	// Attempts counts unsettled tries (a failing model call stops being
	// resent after maxModelAttempts).
	Attempts   int       `firestore:"attempts,omitempty" json:"-"`
	Reason     string    `firestore:"reason,omitempty" json:"reason,omitempty"`
	ReceivedAt time.Time `firestore:"received_at" json:"received_at"`
	CreatedAt  time.Time `firestore:"created_at" json:"created_at"`
}

// Records stores mail records.
type Records interface {
	// Create writes r unless its id exists (store.ErrExists): one record
	// per Gmail message, so a redelivered message changes nothing.
	Create(ctx context.Context, r Record) error
	Get(ctx context.Context, id string) (Record, error)
	Put(ctx context.Context, r Record) error
	ListByStatus(ctx context.Context, uid, status string) ([]Record, error)
	DeleteAll(ctx context.Context, uid string) error
}

// Budget guards model calls: an own daily call count, and the monthly
// spend ceiling shared with tailor (usage/gemini_month_YYYY-MM).
type Budget interface {
	// Reserve counts the call and reserves worst micro-USD; it returns
	// "ok", "daily" or "month".
	Reserve(ctx context.Context, dayKey string, cap int, monthKey string, worst, ceiling int64, callID string) (string, error)
	// Settle replaces a reservation with the actual cost, once.
	Settle(ctx context.Context, monthKey, callID string, actual int64) error
}

// RecordID is one per owner, account and Gmail message.
func RecordID(uid, accountID, messageID string) string {
	return uid + "__" + accountID + "_" + strings.Map(func(r rune) rune {
		if r == '/' {
			return '_'
		}
		return r
	}, messageID)
}

// --- Firestore

type FirestoreRecords struct{ C *firestore.Client }

func (f FirestoreRecords) col() *firestore.CollectionRef { return f.C.Collection("mail_events") }

func (f FirestoreRecords) Create(ctx context.Context, r Record) error {
	_, err := f.col().Doc(r.ID).Create(ctx, r)
	if status.Code(err) == codes.AlreadyExists {
		return store.ErrExists
	}
	return err
}

func (f FirestoreRecords) Get(ctx context.Context, id string) (Record, error) {
	s, err := f.col().Doc(id).Get(ctx)
	if status.Code(err) == codes.NotFound {
		return Record{}, store.ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	var r Record
	err = s.DataTo(&r)
	r.ID = id
	return r, err
}

func (f FirestoreRecords) Put(ctx context.Context, r Record) error {
	_, err := f.col().Doc(r.ID).Set(ctx, r)
	return err
}

func (f FirestoreRecords) ListByStatus(ctx context.Context, uid, st string) ([]Record, error) {
	docs, err := f.col().Where("uid", "==", uid).Where("status", "==", st).Limit(200).Documents(ctx).GetAll()
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(docs))
	for _, d := range docs {
		var r Record
		if err := d.DataTo(&r); err != nil {
			return nil, err
		}
		r.ID = d.Ref.ID
		out = append(out, r)
	}
	sortRecords(out)
	return out, nil
}

func (f FirestoreRecords) DeleteAll(ctx context.Context, uid string) error {
	// Bounded: a delete that keeps failing returns an error instead of
	// looping (the profile cascade then fails and is retried).
	for range 100 {
		docs, err := f.col().Where("uid", "==", uid).Limit(400).Documents(ctx).GetAll()
		if err != nil {
			return err
		}
		if len(docs) == 0 {
			return nil
		}
		bw := f.C.BulkWriter(ctx)
		jobs := make([]*firestore.BulkWriterJob, 0, len(docs))
		for _, d := range docs {
			j, err := bw.Delete(d.Ref)
			if err != nil {
				bw.End()
				return err
			}
			jobs = append(jobs, j)
		}
		bw.End()
		for _, j := range jobs {
			if _, err := j.Results(); err != nil {
				return err
			}
		}
	}
	return errors.New("mail_events: records left after 100 delete rounds")
}

type FirestoreBudget struct{ C *firestore.Client }

func (f FirestoreBudget) Reserve(ctx context.Context, dayKey string, cap int, monthKey string, worst, ceiling int64, callID string) (string, error) {
	day, month := f.C.Collection("usage").Doc(dayKey), f.C.Collection("usage").Doc(monthKey)
	got := ""
	err := f.C.RunTransaction(ctx, func(ctx context.Context, t *firestore.Transaction) error {
		// Both reads before any write; a retried transaction rereads, so the
		// count and the reservation land once.
		d, err := t.Get(day)
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		m, err := t.Get(month)
		if err != nil && status.Code(err) != codes.NotFound {
			return err
		}
		n := intField(d, "calls")
		spent := intField(m, "micro_usd")
		switch {
		case n >= int64(cap):
			got = "daily"
			return nil
		case spent+worst > ceiling:
			got = "month"
			return nil
		}
		if err := t.Set(day, map[string]any{"calls": n + 1}); err != nil {
			return err
		}
		got = "ok"
		return t.Set(month, map[string]any{"micro_usd": spent + worst, "pending": map[string]any{callID: worst}}, firestore.MergeAll)
	})
	return got, err
}

func (f FirestoreBudget) Settle(ctx context.Context, monthKey, callID string, actual int64) error {
	month := f.C.Collection("usage").Doc(monthKey)
	return f.C.RunTransaction(ctx, func(ctx context.Context, t *firestore.Transaction) error {
		m, err := t.Get(month)
		if err != nil {
			return err
		}
		pending, _ := m.Data()["pending"].(map[string]any)
		w, ok := pending[callID]
		if !ok {
			return nil // already settled
		}
		worst := toInt(w)
		return t.Update(month, []firestore.Update{
			{Path: "micro_usd", Value: intField(m, "micro_usd") - worst + actual},
			{FieldPath: firestore.FieldPath{"pending", callID}, Value: firestore.Delete},
		})
	})
}

func intField(s *firestore.DocumentSnapshot, k string) int64 {
	if s == nil || !s.Exists() {
		return 0
	}
	return toInt(s.Data()[k])
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int:
		return int64(x)
	case float64:
		return int64(x)
	}
	return 0
}

// --- in memory, for tests and the local stack without Firestore

type MemRecords struct {
	mu sync.Mutex
	m  map[string]Record
}

func (s *MemRecords) Create(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]Record{}
	}
	if _, ok := s.m[r.ID]; ok {
		return store.ErrExists
	}
	s.m[r.ID] = r
	return nil
}

func (s *MemRecords) Get(_ context.Context, id string) (Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.m[id]
	if !ok {
		return Record{}, store.ErrNotFound
	}
	return r, nil
}

func (s *MemRecords) Put(_ context.Context, r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]Record{}
	}
	s.m[r.ID] = r
	return nil
}

func (s *MemRecords) ListByStatus(_ context.Context, uid, st string) ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Record{}
	for _, r := range s.m {
		if r.UID == uid && r.Status == st {
			out = append(out, r)
		}
	}
	sortRecords(out)
	return out, nil
}

func (s *MemRecords) DeleteAll(_ context.Context, uid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, r := range s.m {
		if r.UID == uid {
			delete(s.m, id)
		}
	}
	return nil
}

// All is every record (tests).
func (s *MemRecords) All() []Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Record
	for _, r := range s.m {
		out = append(out, r)
	}
	sortRecords(out)
	return out
}

type MemBudget struct {
	mu    sync.Mutex
	Calls map[string]int
	Spent map[string]int64
	pend  map[string]int64
}

func (b *MemBudget) Reserve(_ context.Context, dayKey string, cap int, monthKey string, worst, ceiling int64, callID string) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Calls == nil {
		b.Calls, b.Spent, b.pend = map[string]int{}, map[string]int64{}, map[string]int64{}
	}
	if b.Calls[dayKey] >= cap {
		return "daily", nil
	}
	if b.Spent[monthKey]+worst > ceiling {
		return "month", nil
	}
	b.Calls[dayKey]++
	b.Spent[monthKey] += worst
	b.pend[callID] = worst
	return "ok", nil
}

func (b *MemBudget) Settle(_ context.Context, monthKey, callID string, actual int64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	w, ok := b.pend[callID]
	if !ok {
		return nil
	}
	delete(b.pend, callID)
	b.Spent[monthKey] += actual - w
	return nil
}

func sortRecords(rs []Record) {
	sort.Slice(rs, func(i, j int) bool {
		if !rs[i].ReceivedAt.Equal(rs[j].ReceivedAt) {
			return rs[i].ReceivedAt.After(rs[j].ReceivedAt)
		}
		return rs[i].ID < rs[j].ID
	})
}
