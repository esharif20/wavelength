package capture

import (
	"context"
	"os"
	"testing"
)

// TestLiveGreenhouse reads one public posting; it runs only with CAPTURE_LIVE=1.
func TestLiveGreenhouse(t *testing.T) {
	if os.Getenv("CAPTURE_LIVE") == "" {
		t.Skip("set CAPTURE_LIVE=1")
	}
	ref, ok := Parse(os.Getenv("CAPTURE_URL"))
	if !ok {
		t.Fatal("CAPTURE_URL is not a supported posting")
	}
	p, err := NewClient().Fetch(context.Background(), ref)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s | %s | %s | %d chars | %s", p.Title, p.Company, p.Location, len(p.Text), p.PublishedAt)
}
