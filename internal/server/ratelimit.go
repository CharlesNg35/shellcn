package server

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// rateLimiter is a small per-key token-bucket limiter used to throttle
// unauthenticated endpoints (login) against online brute force. Idle keys are
// swept opportunistically so the map cannot grow without bound.
type rateLimiter struct {
	mu        sync.Mutex
	clients   map[string]*rateClient
	limit     rate.Limit
	burst     int
	ttl       time.Duration
	lastSweep time.Time
	now       func() time.Time
}

type rateClient struct {
	limiter *rate.Limiter
	seen    time.Time
}

// newRateLimiter builds a limiter allowing burst requests up to limit/sec per key.
func newRateLimiter(limit rate.Limit, burst int) *rateLimiter {
	return &rateLimiter{
		clients: map[string]*rateClient{},
		limit:   limit,
		burst:   burst,
		ttl:     15 * time.Minute,
		now:     time.Now,
	}
}

// allow reports whether the key may proceed, consuming one token if so.
func (rl *rateLimiter) allow(key string) bool {
	now := rl.now()
	rl.mu.Lock()
	defer rl.mu.Unlock()
	if now.Sub(rl.lastSweep) > rl.ttl {
		cutoff := now.Add(-rl.ttl)
		for k, c := range rl.clients {
			if c.seen.Before(cutoff) {
				delete(rl.clients, k)
			}
		}
		rl.lastSweep = now
	}
	c, ok := rl.clients[key]
	if !ok {
		c = &rateClient{limiter: rate.NewLimiter(rl.limit, rl.burst)}
		rl.clients[key] = c
	}
	c.seen = now
	return c.limiter.Allow()
}

// loginRateLimit throttles login attempts per client address, and per
// connecting peer with a budget a whole proxied office can share: the client
// address comes from trusted forwarding headers, so a trust list that is too
// wide must not leave logins unlimited.
func (s *Server) loginRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		clientOK := s.loginLimiter == nil || s.loginLimiter.allow(clientIP(r))
		peerOK := s.peerLoginLimiter == nil || s.peerLoginLimiter.allow(peerIP(r))
		if !clientOK || !peerOK {
			writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: "too many attempts; try again later"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

// peerIP is the connecting peer's address, ignoring forwarding headers.
func peerIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if addr, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		return addr.WithZone("").Unmap().String()
	}
	return host
}
