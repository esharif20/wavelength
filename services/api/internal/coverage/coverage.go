// Package coverage asks ingest to find companies no source covers (owner
// ask: "ai engineer runna" found nothing because Runna's Ashby board was not
// among the seeds). Ingest probes the public boards, follows a board whose
// identity checks out and polls it once; its jobs then reach search in
// seconds. Ingest owns the probes, the 7-day miss cache and the daily cap.
package coverage

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

// Board is a public ATS board.
type Board struct {
	Type string `json:"type"`
	Slug string `json:"slug"`
}

// Seek is one name's outcome, as ingest's discover.Seek: status is known,
// missed, capped, added or not_found.
type Seek struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	CompanyID string `json:"company_id,omitempty"`
	Company   string `json:"company,omitempty"`
	Board     *Board `json:"board,omitempty"`
	Roles     int    `json:"roles"`
	Published int    `json:"published"`
}

// Client calls ingest's POST /discover/names.
type Client struct {
	HTTP *http.Client
	URL  string // ingest's base URL
}

// Names looks for each name; ingest probes at most five.
func (c *Client) Names(ctx context.Context, names []string) ([]Seek, error) {
	body, _ := json.Marshal(map[string]any{"names": names})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL+"/discover/names", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return nil, fmt.Errorf("ingest /discover/names: HTTP %d: %s", res.StatusCode, b)
	}
	var out struct {
		Results []Seek `json:"results"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out); err != nil {
		return nil, err
	}
	return out.Results, nil
}
