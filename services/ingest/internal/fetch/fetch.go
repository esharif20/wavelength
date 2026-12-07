// Package fetch is the polite HTTP client every job source goes through: at
// least Interval between calls to one host, conditional GETs with the stored
// validators, and ErrNotModified on 304 so callers write nothing.
package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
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
	// Slow holds a longer spacing for hosts by suffix. Workday's tenants answered 429 at one call a second, so
	// *.myworkdayjobs.com gets one call per 10 s. A longer Interval still wins.
	Slow map[string]time.Duration

	mu   sync.Mutex
	next map[string]time.Time // earliest time the next call to a host may start
}

// New returns a Client with a 1 s per-host interval and a 60 s timeout.
func New(userAgent string) *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 60 * time.Second},
		Interval:  time.Second,
		Slow:      map[string]time.Duration{".myworkdayjobs.com": 10 * time.Second},
		UserAgent: userAgent,
		Now:       time.Now,
		Sleep:     sleepCtx,
	}
}

type budgetKey struct{}

// WithBudget lets one request run past the client's timeout (body included):
// the Workable feed is one XML document of every UK job, and 60 s cut it off
// mid-body on 2026-12-04 15:47 (the whole poll then waited 24 h).
func WithBudget(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, budgetKey{}, d)
}

type spoolKey struct{}

// WithSpool makes a GET read its whole body (at most max bytes on the wire, asked for as gzip) before it
// returns, then gunzip as the caller reads. Workable's feed is 148 MB gzip / 894 MB XML: parsed while it
// streamed, the connection stayed open past Workable's cut-off at about 60 s (2026-12-04 17:31, HTTP/2 stream
// reset at 62.7 s), though the download alone takes about 46 s.
func WithSpool(ctx context.Context, max int64) context.Context {
	return context.WithValue(ctx, spoolKey{}, max)
}

// spool reads r into 4 MB chunks, so a body of unknown length never doubles a buffer.
func spool(r io.Reader, max int64) (io.Reader, error) {
	var parts []io.Reader
	var n int64
	lr := io.LimitReader(r, max+1)
	for {
		b := make([]byte, 4<<20)
		k, err := io.ReadFull(lr, b)
		n += int64(k)
		if k > 0 {
			parts = append(parts, bytes.NewReader(b[:k]))
		}
		if n > max {
			return nil, fmt.Errorf("body over %d bytes", max)
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return io.MultiReader(parts...), nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// Budget is the longer budget a context carries for its request, if any.
func Budget(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(budgetKey{}).(time.Duration)
	return d, ok
}

// httpFor is the client for one request: the shared one, or a copy (same
// transport and pool) with the context's longer budget.
func (c *Client) httpFor(ctx context.Context) *http.Client {
	d, ok := Budget(ctx)
	if !ok || c.HTTP == nil || c.HTTP.Timeout == 0 || d <= c.HTTP.Timeout {
		return c.HTTP
	}
	long := *c.HTTP
	long.Timeout = d
	return &long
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
	gap := c.Interval
	for suffix, d := range c.Slow {
		if strings.HasSuffix(host, suffix) && d > gap {
			gap = d
		}
	}
	c.next[host] = start.Add(gap)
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
	max, spooled := ctx.Value(spoolKey{}).(int64)
	if spooled {
		// Asked for by hand so the transport hands back the gzip bytes undecoded: spooled is 148 MB, not 894.
		req.Header.Set("Accept-Encoding", "gzip")
	}
	resp, err := c.httpFor(ctx).Do(req)
	if err != nil {
		return nil, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
		body := resp.Body
		if spooled {
			r, err := spool(resp.Body, max)
			resp.Body.Close()
			if err != nil {
				return nil, fmt.Errorf("GET %s: %w", rawURL, err)
			}
			if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
				zr, err := gzip.NewReader(r)
				if err != nil {
					return nil, fmt.Errorf("GET %s: %w", rawURL, err)
				}
				r = zr
			}
			body = io.NopCloser(r)
		}
		return &Response{Body: body, Validators: Validators{
			ETag:         resp.Header.Get("ETag"),
			LastModified: resp.Header.Get("Last-Modified"),
		}}, nil
	case http.StatusNotModified:
		resp.Body.Close()
		return nil, ErrNotModified
	case http.StatusTooManyRequests:
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %w", rawURL, &RateLimitError{URL: rawURL, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), c.Now())})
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
			return nil, fmt.Errorf("POST %s: %w", rawURL, &RateLimitError{URL: rawURL, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"), c.Now())})
		}
		return nil, fmt.Errorf("POST %s: %d %s", rawURL, resp.StatusCode, b)
	}
	return &Response{Body: resp.Body}, nil
}

// ErrRateLimited marks a 429 from the host: stop calling it for this poll.
var ErrRateLimited = errors.New("rate limited")

// RateLimitError is a 429 with the host's Retry-After (0 when it sent none or an unreadable one). It matches
// ErrRateLimited under errors.Is.
type RateLimitError struct {
	URL        string
	RetryAfter time.Duration
}

func (e *RateLimitError) Error() string        { return ErrRateLimited.Error() }
func (e *RateLimitError) Is(target error) bool { return target == ErrRateLimited }

// RetryAfterOf is the Retry-After a rate-limited error carried, or 0.
func RetryAfterOf(err error) time.Duration {
	var rl *RateLimitError
	if errors.As(err, &rl) {
		return rl.RetryAfter
	}
	return 0
}

// parseRetryAfter reads delay-seconds or an HTTP date; anything else, or a time in the past, is 0.
func parseRetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if n, err := strconv.Atoi(v); err == nil {
		return max(time.Duration(n)*time.Second, 0)
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(t.Sub(now), 0)
	}
	return 0
}
