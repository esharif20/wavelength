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
	fields := map[string]any{
		"name":    c.Name,
		"domain":  c.Domain,
		"ats":     map[string]any{"type": c.ATS.Type, "slug": c.ATS.Slug},
		"stage":   c.Stage,
		"tags":    c.Tags,
	}
	// Sponsor is written only on a register match, so a seed run without the
	// register never clears a flag an earlier run set.
	if c.Sponsor != nil {
		fields["sponsor"] = *c.Sponsor
	}
	// Signal handles are written only when known, so a seed without them
	// never clears one set some other way.
	if c.GitHubOrg != "" {
		fields["github_org"] = c.GitHubOrg
	}
	if c.CHNumber != "" {
		fields["companies_house_number"] = c.CHNumber
	}
	_, err := w.Client.Collection("companies").Doc(id).Set(ctx, fields, firestore.MergeAll)
	return err
}
