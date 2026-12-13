package server

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// proxyAuditWindow is how long safe proxied requests are counted before their
// summary row is written.
const proxyAuditWindow = time.Minute

const proxyAuditPathLimit = 256

// proxyAudit keeps a proxied web app from writing one audit row per asset: the
// first safe request of a user on a connection is recorded at once, the rest
// are counted and summarized once per window. Requests that can change state
// are recorded one by one.
type proxyAudit struct {
	window time.Duration
	record func(ctx context.Context, res resolved, params map[string]string)

	mu      sync.Mutex
	tallies map[proxyAuditKey]*proxyTally
}

type proxyAuditKey struct{ userID, connID string }

type proxyTally struct {
	ctx       context.Context
	res       resolved
	requests  int
	firstPath string
	lastPath  string
	timer     *time.Timer
}

func newProxyAudit(window time.Duration, record func(context.Context, resolved, map[string]string)) *proxyAudit {
	return &proxyAudit{window: window, record: record, tallies: map[proxyAuditKey]*proxyTally{}}
}

func (a *proxyAudit) request(ctx context.Context, res resolved, method, path string) {
	path = auditProxyPath(path)
	if !safeProxyMethod(method) {
		a.record(ctx, res, map[string]string{"method": method, "path": path})
		return
	}
	key := proxyAuditKey{userID: res.user.ID, connID: res.conn.ID}
	a.mu.Lock()
	defer a.mu.Unlock()
	if t := a.tallies[key]; t != nil {
		if t.requests == 0 {
			t.firstPath = path
		}
		t.requests++
		t.lastPath = path
		return
	}
	a.record(ctx, res, map[string]string{"method": method, "path": path})
	t := &proxyTally{ctx: context.WithoutCancel(ctx), res: res}
	t.timer = time.AfterFunc(a.window, func() { a.flush(key, t) })
	a.tallies[key] = t
}

// flush ends one window and writes its summary.
func (a *proxyAudit) flush(key proxyAuditKey, t *proxyTally) {
	a.mu.Lock()
	if a.tallies[key] == t {
		delete(a.tallies, key)
	}
	a.mu.Unlock()
	a.summarize(t)
}

// flushAll writes every pending summary, as the server stops.
func (a *proxyAudit) flushAll() {
	a.mu.Lock()
	pending := a.tallies
	a.tallies = map[proxyAuditKey]*proxyTally{}
	a.mu.Unlock()
	for _, t := range pending {
		if t.timer.Stop() {
			a.summarize(t)
		}
	}
}

// summarize records the requests a window counted after its first, if any. The
// tally is out of the map by now, so no request can still change it.
func (a *proxyAudit) summarize(t *proxyTally) {
	if t.requests == 0 {
		return
	}
	a.record(t.ctx, t.res, map[string]string{
		"requests":   strconv.Itoa(t.requests),
		"first_path": t.firstPath,
		"last_path":  t.lastPath,
		"window":     a.window.String(),
	})
}

func safeProxyMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

// opaqueSegment matches a path segment that looks like a token or key: long,
// and mixing letters and digits.
var opaqueSegment = regexp.MustCompile(`^[A-Za-z0-9_\-.~=+]{20,}$`)

// auditProxyPath is the target path as audited: no query, token-like segments
// redacted, and bounded.
func auditProxyPath(path string) string {
	segs := strings.Split(path, "/")
	for i, seg := range segs {
		if opaqueSegment.MatchString(seg) && strings.ContainsAny(seg, "0123456789") && strings.IndexFunc(seg, isLetter) >= 0 {
			segs[i] = "[redacted]"
		}
	}
	path = strings.Join(segs, "/")
	if utf8.RuneCountInString(path) > proxyAuditPathLimit {
		path = string([]rune(path)[:proxyAuditPathLimit]) + "…"
	}
	return path
}

func isLetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }
