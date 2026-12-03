// Package cvedit is the live CV editor's server side: a direct-bytes
// preview compile (api -> latex /compile, no GCS round trip), a warm-up
// ping, and immutable saved versions of the owner's .tex.
package cvedit

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// Compiler turns .tex into PDF bytes. ms is the latex service's own
// compile time (0 when it did not say).
type Compiler interface {
	Compile(ctx context.Context, tex string) (pdf []byte, ms int, err error)
	Warm(ctx context.Context) error
}

// CompileError is latex's refusal, passed to the owner as is: the editor
// shows Line and Errors (TeX's "!" lines) next to the last good PDF.
type CompileError struct {
	Status  int      `json:"-"`
	Code    string   `json:"code"`
	Message string   `json:"message"`
	Line    *int     `json:"line,omitempty"`
	Errors  []string `json:"errors,omitempty"`
}

func (e *CompileError) Error() string { return e.Code + ": " + e.Message }

// maxPDF matches latex's own output cap (runner.MAX_PDF_BYTES).
const maxPDF = 5 << 20

// Latex calls the private latex service. HTTP carries the ID token on
// Cloud Run (main.go's client()).
type Latex struct {
	URL  string
	HTTP *http.Client
}

func (l *Latex) Compile(ctx context.Context, tex string) ([]byte, int, error) {
	body, _ := json.Marshal(map[string]string{"tex": tex})
	req, err := http.NewRequestWithContext(ctx, "POST", l.URL+"/compile", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPDF+1))
	if err != nil {
		return nil, 0, err
	}
	if resp.StatusCode == 200 {
		if len(data) > maxPDF {
			return nil, 0, &CompileError{Status: 400, Code: "too_large", Message: "the PDF is over 5 MB"}
		}
		ms, _ := strconv.Atoi(resp.Header.Get("X-Compile-Ms"))
		return data, ms, nil
	}
	// 400, 413 and 422 are about the source; anything else is the service.
	switch resp.StatusCode {
	case 400, 413, 422:
		ce := &CompileError{}
		if json.Unmarshal(data, ce) != nil || ce.Code == "" {
			ce.Code, ce.Message = "invalid", "the TeX source did not compile"
		}
		ce.Status = resp.StatusCode
		if ce.Status == 413 {
			ce.Status = 400
		}
		return nil, 0, ce
	}
	// The body is latex's own JSON error, never the source, but keep it out
	// of the error anyway: callers log errors.
	return nil, 0, fmt.Errorf("latex /compile: status %d", resp.StatusCode)
}

// Warm starts a latex instance (min-instances is 0, so the first compile
// after idle would otherwise pay a 5 to 10 s cold start). Cloud Run's front
// end reserves paths ending in "z", so this is /health, not /healthz.
func (l *Latex) Warm(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, "GET", l.URL+"/health", nil)
	if err != nil {
		return err
	}
	resp, err := l.HTTP.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("latex /health: status %d", resp.StatusCode)
	}
	return nil
}
