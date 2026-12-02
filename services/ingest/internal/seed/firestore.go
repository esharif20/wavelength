package seed

import (
	"context"

	"cloud.google.com/go/firestore"
)

// FirestoreWriter writes to the companies collection.
type FirestoreWriter struct{ Client *firestore.Client }

// Put merges the seed-owned fields only, so watched_by is preserved. A
// nil Tags slice would clear tags; Run always sets it.
func (w FirestoreWriter) Put(ctx context.Context, id string, c Company) error {
	_, err := w.Client.Collection("companies").Doc(id).Set(ctx, map[string]any{
		"name":    c.Name,
		"domain":  c.Domain,
		"ats":     map[string]any{"type": c.ATS.Type, "slug": c.ATS.Slug},
		"stage":   c.Stage,
		"sponsor": c.Sponsor,
		"tags":    c.Tags,
	}, firestore.MergeAll)
	return err
}
