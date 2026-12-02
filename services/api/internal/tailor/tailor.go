// Package tailor calls the tailor service's POST /parse, which turns a CV
// .tex into bullets and profile fields without running TeX.
package tailor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// ErrInvalid wraps a 400 from tailor: the .tex could not be parsed.
var ErrInvalid = errors.New("tailor: invalid cv")

type Parsed struct {
	Bullets    []store.Bullet `json:"bullets"`
	Skills     []string       `json:"skills"`
	Seniority  string         `json:"seniority"`
	Locations  []string       `json:"locations"`
	VisaNeeded *bool          `json:"visa_needed"`
}

type Client struct {
	URL  string
	HTTP *http.Client
}

func (c *Client) Parse(ctx context.Context, tex string) (Parsed, error) {
	var out Parsed
	body, _ := json.Marshal(map[string]string{"tex": tex})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/parse", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 400 || resp.StatusCode == 422 {
		var e struct {
			Message string `json:"message"`
			Detail  any    `json:"detail"`
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = json.Unmarshal(b, &e)
		return out, fmt.Errorf("%w: %s", ErrInvalid, e.Message)
	}
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("tailor /parse: HTTP %d", resp.StatusCode)
	}
	err = json.NewDecoder(resp.Body).Decode(&out)
	return out, err
}
