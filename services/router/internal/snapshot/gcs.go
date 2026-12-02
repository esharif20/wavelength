package snapshot

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/oauth2/google"
)

// GCS reads objects over the Cloud Storage JSON API. It talks plain HTTP to
// fake-gcs-server when STORAGE_EMULATOR_HOST is set, and uses Application
// Default Credentials otherwise. The full storage client would add tens of
// MB of dependencies for a single GET.
type GCS struct {
	base   string
	bucket string
	client *http.Client
}

// NewGCS builds a reader for bucket. emulatorHost is STORAGE_EMULATOR_HOST.
func NewGCS(ctx context.Context, bucket, emulatorHost string) (*GCS, error) {
	if emulatorHost != "" {
		base := emulatorHost
		if !strings.Contains(base, "://") {
			base = "http://" + base
		}
		return &GCS{base: strings.TrimRight(base, "/"), bucket: bucket, client: http.DefaultClient}, nil
	}
	c, err := google.DefaultClient(ctx, "https://www.googleapis.com/auth/devstorage.read_only")
	if err != nil {
		return nil, fmt.Errorf("gcs credentials: %w", err)
	}
	return &GCS{base: "https://storage.googleapis.com", bucket: bucket, client: c}, nil
}

func (g *GCS) Get(ctx context.Context, name string) ([]byte, error) {
	u := fmt.Sprintf("%s/storage/v1/b/%s/o/%s?alt=media", g.base, url.PathEscape(g.bucket), url.PathEscape(name))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := g.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%s: %w", name, ErrNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("gcs get %s: %s: %s", name, resp.Status, b)
	}
	return io.ReadAll(resp.Body)
}
