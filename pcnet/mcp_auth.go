package main

// The public door. Claude's custom connectors cannot send a header (only OAuth or nothing), so the secret is
// part of the path: https://<node>.ts.net/<secret>/mcp. Clients that can send a header (Claude Code) may use
// /mcp with "Authorization: Bearer <secret>". Everything else gets a plain 404, so the address looks empty.

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	maxFailures   = 10
	lockoutPeriod = 15 * time.Minute
	maxBodyBytes  = 256 << 10
)

// newSecret makes a 32-byte random secret, URL-safe.
func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type authGate struct {
	secret func() string
	next   http.Handler
	// allow, when set, limits callers to these networks (Anthropic's egress range).
	allow []*net.IPNet

	mu    sync.Mutex
	fails map[string]*failRec
	now   func() time.Time
}

type failRec struct {
	n     int
	until time.Time
	last  time.Time
}

func newAuthGate(secret func() string, next http.Handler, allow []*net.IPNet) *authGate {
	return &authGate{secret: secret, next: next, allow: allow, fails: map[string]*failRec{}, now: time.Now}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func eq(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (g *authGate) locked(ip string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	f := g.fails[ip]
	return f != nil && g.now().Before(f.until)
}

func (g *authGate) fail(ip string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	f := g.fails[ip]
	if f == nil || now.Sub(f.last) > lockoutPeriod {
		f = &failRec{}
		g.fails[ip] = f
	}
	f.n++
	f.last = now
	if f.n >= maxFailures {
		f.until = now.Add(lockoutPeriod)
		f.n = 0
		mcpLogf("too many wrong addresses from %s, ignoring it for %s", ip, lockoutPeriod)
	}
	if len(g.fails) > 10000 { // keep memory bounded
		for k, v := range g.fails {
			if now.Sub(v.last) > lockoutPeriod {
				delete(g.fails, k)
			}
		}
	}
}

func (g *authGate) allowed(ip string) bool {
	if len(g.allow) == 0 {
		return true
	}
	p := net.ParseIP(ip)
	if p == nil {
		return false
	}
	for _, n := range g.allow {
		if n.Contains(p) {
			return true
		}
	}
	return false
}

func (g *authGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ip := clientIP(r)
	if !g.allowed(ip) || g.locked(ip) {
		http.NotFound(w, r)
		return
	}
	secret := g.secret()
	ok := false
	if secret != "" {
		switch {
		case strings.HasPrefix(r.URL.Path, "/") && strings.Count(r.URL.Path, "/") == 2 && strings.HasSuffix(r.URL.Path, "/mcp"):
			ok = eq(strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/"), "/mcp"), secret)
		case r.URL.Path == "/mcp":
			ok = eq(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), secret)
		}
	}
	if !ok {
		g.fail(ip)
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	g.next.ServeHTTP(w, r)
}

// anthropicEgress is the published range Claude's connectors call from.
func anthropicEgress() []*net.IPNet {
	_, n, _ := net.ParseCIDR("160.79.104.0/21")
	return []*net.IPNet{n}
}
