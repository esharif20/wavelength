// Package fetch is the polite HTTP client every job source goes through: at
// least Interval between calls to one host, conditional GETs with the stored
// validators, and ErrNotModified on 304 so callers write nothing.
package fetch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// ErrNotModified means the server answered 304 to the stored validators.
var ErrNotModified = errors.New("not modified")

// Validators are the cache validators from the last 200 for one URL.
type Validators struct {
	ETag         string `firestore:"etag" json:"etag"`
	LastModified string `firestore:"last_modified" json:"last_modified"`
}

// Client spaces calls per host. Sleep and Now are injected so tests can check
// the spacing without waiting.
type Client struct {
	HTTP      *http.Client
	Interval  time.Duration
	UserAgent string
	Now       func() time.Time
	Sleep     func(context.Context, time.Duration) error

	mu   sync.Mutex
	next map[string]time.Time // earliest time the next call to a host may start
}

// New returns a Client with a 1 s per-host interval and a 60 s timeout.
func New(userAgent string) *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 60 * time.Second},
		Interval:  time.Second,
		UserAgent: userAgent,
		Now:       time.Now,
		Sleep:     sleepCtx,
	}
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// wait reserves the next slot for host and sleeps until it starts. Reserving
// under the lock keeps concurrent callers to one host in a queue.
func (c *Client) wait(ctx context.Context, host string) error {
	c.mu.Lock()
	if c.next == nil {
		c.next = map[string]time.Time{}
	}
	now := c.Now()
	start := c.next[host]
	if start.Before(now) {
		start = now
	}
	c.next[host] = start.Add(c.Interval)
	c.mu.Unlock()
	if d := start.Sub(now); d > 0 {
		return c.Sleep(ctx, d)
	}
	return nil
}

// Response is an open 200 body plus the validators to store for next time.
// The caller closes Body.
type Response struct {
	Body       io.ReadCloser
	Validators Validators
}

// Get sends a conditional GET. It returns ErrNotModified on 304 and an error
// for any other non-200 status.
func (c *Client) Get(ctx context.Context, rawURL string, v Validators) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if err := c.wait(ctx, u.Host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	// Workday answers its cxs JSON endpoints with an HTML error page unless the request asks for JSON.
	if strings.Contains(u.Path, "/wday/cxs/") {
		req.Header.Set("Accept", "application/json")
	}
	if v.ETag != "" {
		req.Header.Set("If-None-Match", v.ETag)
	}
	if v.LastModified != "" {
		req.Header.Set("If-Modified-Since", v.LastModified)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return &Response{Body: resp.Body, Validators: Validators{
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
		}}, nil
	case http.StatusNotModified:
		resp.Body.Close()
		return nil, ErrNotModified
	case http.StatusTooManyRequests:
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %w", rawURL, ErrRateLimited)
	default:
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		resp.Body.Close()
		return nil, &StatusError{URL: rawURL, Code: resp.StatusCode, Body: string(b)}
	}
}

// StatusError is a GET answered with a status other than 200, 304 or 429.
type StatusError struct {
	URL  string
	Code int
	Body string
}

func (e *StatusError) Error() string { return fmt.Sprintf("GET %s: %d %s", e.URL, e.Code, e.Body) }

// Gone reports a 404 or 410 for one page: the thing it showed is gone.
func Gone(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && (se.Code == http.StatusNotFound || se.Code == http.StatusGone)
}

// Post sends a JSON body, spaced per host like Get. There are no validators:
// the APIs that need a POST (Workday's list) answer no 304. It returns an
// error for any non-200 status; a 429 is named so callers can stop early.
func (c *Client) Post(ctx context.Context, rawURL string, body []byte) (*Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if err := c.wait(ctx, u.Host); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
		resp.Body.Close()
		if resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("POST %s: %w", rawURL, ErrRateLimited)
		}
		return nil, fmt.Errorf("POST %s: %d %s", rawURL, resp.StatusCode, b)
	}
	return &Response{Body: resp.Body}, nil
}

// ErrRateLimited marks a 429 from the host: stop calling it for this poll.
var ErrRateLimited = errors.New("rate limited")
