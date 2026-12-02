// Package matchers holds one gRPC client per matcher worker, addressed by
// the MATCHERS env var: "matcher-0=host:9000,matcher-1=host:9000,...".
package matchers

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"cloud.google.com/go/compute/metadata"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	wavelengthv1 "github.com/esharif20/wavelength/gen/go/wavelength/v1"
)

// Clients implements route.Matchers over gRPC.
type Clients struct {
	clients map[string]wavelengthv1.MatcherClient
	conns   []*grpc.ClientConn
}

// Parse reads the MATCHERS spec into worker -> address.
func Parse(spec string) (map[string]string, error) {
	out := map[string]string{}
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, addr, ok := strings.Cut(part, "=")
		if !ok || name == "" || addr == "" {
			return nil, fmt.Errorf("MATCHERS entry %q: want name=host:port", part)
		}
		out[name] = addr
	}
	return out, nil
}

// Dial connects lazily to every worker. Port 443 means a Cloud Run
// service: TLS plus a Google ID token for that service, because matchers
// are deployed without public access. Other ports are plaintext h2c.
func Dial(workers map[string]string) (*Clients, error) {
	c := &Clients{clients: map[string]wavelengthv1.MatcherClient{}}
	for name, addr := range workers {
		opts := []grpc.DialOption{grpc.WithTransportCredentials(insecure.NewCredentials())}
		if _, port, _ := net.SplitHostPort(addr); port == "443" {
			host, _, _ := net.SplitHostPort(addr)
			opts = []grpc.DialOption{
				grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{})),
				grpc.WithPerRPCCredentials(&idToken{audience: "https://" + host}),
			}
		}
		conn, err := grpc.NewClient(addr, opts...)
		if err != nil {
			c.Close()
			return nil, fmt.Errorf("dial %s at %s: %w", name, addr, err)
		}
		c.conns = append(c.conns, conn)
		c.clients[name] = wavelengthv1.NewMatcherClient(conn)
	}
	return c, nil
}

func (c *Clients) Close() {
	for _, conn := range c.conns {
		conn.Close()
	}
}

func (c *Clients) Workers() []string {
	ws := make([]string, 0, len(c.clients))
	for w := range c.clients {
		ws = append(ws, w)
	}
	sort.Strings(ws)
	return ws
}

func (c *Clients) Match(ctx context.Context, worker string, req *wavelengthv1.MatchRequest) (*wavelengthv1.MatchResponse, error) {
	cl, ok := c.clients[worker]
	if !ok {
		return nil, fmt.Errorf("unknown worker %q (not in MATCHERS)", worker)
	}
	return cl.Match(ctx, req)
}

func (c *Clients) SetFault(ctx context.Context, worker string, req *wavelengthv1.FaultRequest) error {
	cl, ok := c.clients[worker]
	if !ok {
		return fmt.Errorf("unknown worker %q (not in MATCHERS)", worker)
	}
	_, err := cl.SetFault(ctx, req)
	return err
}

// idToken fetches a Cloud Run ID token from the metadata server and keeps
// it until 5 minutes before its 1 hour lifetime ends.
type idToken struct {
	audience string
	mu       sync.Mutex
	token    string
	expires  time.Time
}

func (t *idToken) GetRequestMetadata(ctx context.Context, _ ...string) (map[string]string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if time.Now().After(t.expires) {
		tok, err := metadata.GetWithContext(ctx, "instance/service-accounts/default/identity?audience="+t.audience)
		if err != nil {
			return nil, fmt.Errorf("id token for %s: %w", t.audience, err)
		}
		t.token, t.expires = tok, time.Now().Add(55*time.Minute)
	}
	return map[string]string{"authorization": "Bearer " + t.token}, nil
}

func (t *idToken) RequireTransportSecurity() bool { return true }
