// Package pubsub decodes Pub/Sub push requests and publishes messages over
// the Pub/Sub REST API (emulator when PUBSUB_EMULATOR_HOST is set).
package pubsub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/oauth2/google"
)

// Push is the body Pub/Sub POSTs to a push endpoint.
type Push struct {
	Message struct {
		Data      []byte            `json:"data"` // base64 in JSON
		MessageID string            `json:"messageId"`
		Attrs     map[string]string `json:"attributes"`
	} `json:"message"`
	Subscription string `json:"subscription"`
}

// DecodePush reads a push request body.
func DecodePush(r io.Reader) (*Push, error) {
	var p Push
	if err := json.NewDecoder(r).Decode(&p); err != nil {
		return nil, fmt.Errorf("decode push body: %w", err)
	}
	return &p, nil
}

// Publisher publishes to one topic.
type Publisher struct {
	url    string
	client *http.Client
}

// NewPublisher publishes to projects/<project>/topics/<topic>.
func NewPublisher(ctx context.Context, project, topic, emulatorHost string) (*Publisher, error) {
	path := fmt.Sprintf("/v1/projects/%s/topics/%s:publish", project, topic)
	if emulatorHost != "" {
		base := emulatorHost
		if !strings.Contains(base, "://") {
			base = "http://" + base
		}
		return &Publisher{url: strings.TrimRight(base, "/") + path, client: http.DefaultClient}, nil
	}
	c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/pubsub")
	if err != nil {
		return nil, fmt.Errorf("pubsub credentials: %w", err)
	}
	return &Publisher{url: "https://pubsub.googleapis.com" + path, client: c}, nil
}

// Publish sends one message with data as its payload.
func (p *Publisher) Publish(ctx context.Context, data []byte) error {
	body, _ := json.Marshal(map[string]any{
		"messages": []map[string]string{{"data": base64.StdEncoding.EncodeToString(data)}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("publish: %s: %s", resp.Status, b)
	}
	return nil
}
