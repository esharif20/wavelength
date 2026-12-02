// Package embed calls the embedder service's POST /embed.
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type Client struct {
	URL  string
	HTTP *http.Client
}

func New(url string) *Client {
	// The embedder scales to zero; a cold start loads the model, so allow it time.
	return &Client{URL: url, HTTP: &http.Client{Timeout: 60 * time.Second}}
}

// Embed returns one unit-normalised 384-d vector per text.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float64, error) {
	body, _ := json.Marshal(map[string]any{"texts": texts})
	req, err := http.NewRequestWithContext(ctx, "POST", c.URL+"/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("embedder: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Dim     int         `json:"dim"`
		Vectors [][]float64 `json:"vectors"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Vectors) != len(texts) {
		return nil, fmt.Errorf("embedder: %d vectors for %d texts", len(out.Vectors), len(texts))
	}
	return out.Vectors, nil
}
