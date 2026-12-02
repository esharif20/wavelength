package lab

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/esharif20/wavelength/services/api/internal/store"
)

// RouterFaults calls the router's POST /admin/faults, which forwards to the
// matcher. The router has no auth of its own on that route; the api is its
// only caller.
type RouterFaults struct {
	URL  string
	HTTP *http.Client
}

func (r RouterFaults) SetFault(ctx context.Context, worker string, f store.Fault) error {
	c := r.HTTP
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	body, _ := json.Marshal(map[string]any{"worker": worker, "kind": f.Kind, "delay_ms": f.DelayMS})
	req, err := http.NewRequestWithContext(ctx, "POST", r.URL+"/admin/faults", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("router /admin/faults: HTTP %d", resp.StatusCode)
	}
	return nil
}
