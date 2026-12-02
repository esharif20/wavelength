package seed

import (
	"bufio"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Register is the set of normalised organisation names licensed to sponsor
// Skilled Worker visas.
type Register struct{ names map[string]struct{} }

// Has reports whether the normalised name is on the register. A nil Register
// has no names.
func (r *Register) Has(name string) bool {
	if r == nil {
		return false
	}
	_, ok := r.names[NormalizeName(name)]
	return ok
}

// Len returns the number of distinct normalised names.
func (r *Register) Len() int {
	if r == nil {
		return 0
	}
	return len(r.names)
}

// ParseSponsors reads the Home Office "Register of licensed sponsors: workers"
// CSV (OGL v3.0). Columns are found by header name so reordering is safe. Only
// rows whose Route is "Skilled Worker" count; other routes (Temporary Worker,
// Seasonal Worker) do not cover a graduate hire. Rows are of varying width in
// the wild, so ragged records are tolerated.
func ParseSponsors(r io.Reader) (*Register, error) {
	// A leading BOM would glue itself to a quoted first header field.
	br := bufio.NewReader(r)
	if b, err := br.Peek(3); err == nil && string(b) == "\ufeff" {
		br.Discard(3)
	}
	cr := csv.NewReader(br)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	head, err := cr.Read()
	if err != nil {
		return nil, fmt.Errorf("sponsor csv header: %w", err)
	}
	nameCol, routeCol := -1, -1
	for i, h := range head {
		h = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		switch h {
		case "organisation name":
			nameCol = i
		case "route":
			routeCol = i
		}
	}
	if nameCol < 0 || routeCol < 0 {
		return nil, errors.New(`sponsor csv: need "Organisation Name" and "Route" columns`)
	}
	reg := &Register{names: map[string]struct{}{}}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			return reg, nil
		}
		if err != nil {
			return nil, fmt.Errorf("sponsor csv: %w", err)
		}
		if len(rec) <= nameCol || len(rec) <= routeCol {
			continue
		}
		if strings.TrimSpace(rec[routeCol]) != "Skilled Worker" {
			continue
		}
		if n := NormalizeName(rec[nameCol]); n != "" {
			reg.names[n] = struct{}{}
		}
	}
}
