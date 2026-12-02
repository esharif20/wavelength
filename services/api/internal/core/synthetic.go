package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/esharif20/wavelength/services/api/internal/index"
	"github.com/esharif20/wavelength/services/api/internal/vec"
)

// SyntheticPrefix marks Lab subscriptions loaded from lab/out. They have no
// Firestore document (owner "synthetic"), and the prefix lets the delivery
// path skip them without a read per match.
const SyntheticPrefix = "syn_"

func IsSynthetic(id string) bool { return strings.HasPrefix(id, SyntheticPrefix) }

var safeName = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// LoadSynthetic reads dir/name.f32 and dir/name.ids.json (GH-11 output) and
// writes them into the index as one version bump.
func (s *Service) LoadSynthetic(ctx context.Context, dir, name string) (int, int, error) {
	if !safeName.MatchString(name) || strings.Contains(name, "..") {
		return 0, 0, errf("invalid", "bad synthetic set name")
	}
	ids, err := os.ReadFile(filepath.Join(dir, name+".ids.json"))
	if err != nil {
		return 0, 0, errf("not_found", "%s.ids.json: %v", name, err)
	}
	var es []index.Entry
	if err := json.Unmarshal(ids, &es); err != nil {
		return 0, 0, errf("invalid", "%s.ids.json: %v", name, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, name+".f32"))
	if err != nil {
		return 0, 0, errf("not_found", "%s.f32: %v", name, err)
	}
	rows, err := vec.DecodeF32(raw, vec.Dim)
	if err != nil || len(rows) != len(es) {
		return 0, 0, errf("invalid", "%s: %d ids, %d vectors (%v)", name, len(es), len(rows), err)
	}
	for i := range es {
		if !IsSynthetic(es[i].SubID) {
			es[i].SubID = SyntheticPrefix + es[i].SubID
		}
		es[i].Vec = rows[i]
	}
	v, err := s.Index.Apply(ctx, index.Change{Upserts: es})
	if err != nil {
		return 0, 0, fmt.Errorf("index: %w", err)
	}
	return len(es), v, nil
}
