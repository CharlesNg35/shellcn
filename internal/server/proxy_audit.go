package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// proxyAuditWindow is how long a proxied app's static asset fetches are
// counted before their summary row is written.
const proxyAuditWindow = 30 * time.Second

const (
	proxyAuditPathLimit    = 256
	proxyAuditSummaryPaths = 50
)

// proxyAudit keeps a proxied web app from writing one audit row per static
// asset. Asset fetches of a user on a connection are counted per distinct path
// and summarized once per window; every other request — navigations, API
// calls, writes — is recorded on its own row.
type proxyAudit struct {
	window time.Duration
	record func(ctx context.Context, res resolved, params map[string]string)

	mu      sync.Mutex
	closed  bool
	tallies map[proxyAuditKey]*proxyTally
	// flushing counts window summaries being written, which flushAll waits for.
	flushing sync.WaitGroup
}

type proxyAuditKey struct{ userID, connID string }

type proxyTally struct {
	ctx      context.Context
	res      resolved
	requests int
	paths    map[string]int
	others   int
	timer    *time.Timer
}

func newProxyAudit(window time.Duration, record func(context.Context, resolved, map[string]string)) *proxyAudit {
	return &proxyAudit{window: window, record: record, tallies: map[proxyAuditKey]*proxyTally{}}
}

// methodOverrideHeaders are honoured by common web frameworks to run a GET or
// POST as another method upstream.
var methodOverrideHeaders = []string{"X-HTTP-Method-Override", "X-HTTP-Method", "X-Method-Override"}

func (a *proxyAudit) request(ctx context.Context, res resolved, r *http.Request) {
	p := auditProxyPath(r.URL.EscapedPath())
	if !staticAssetRequest(r) {
		params := map[string]string{"method": r.Method, "path": p}
		for _, h := range methodOverrideHeaders {
			if v := r.Header.Get(h); v != "" {
				params["method_override"] = boundAuditText(v)
				break
			}
		}
		if names := queryNames(r.URL.RawQuery); names != "" {
			params["query"] = names
		}
		a.record(ctx, res, params)
		return
	}
	key := proxyAuditKey{userID: res.user.ID, connID: res.conn.ID}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		a.summarize(&proxyTally{ctx: context.WithoutCancel(ctx), res: res, requests: 1, paths: map[string]int{p: 1}})
		return
	}
	t := a.tallies[key]
	if t == nil {
		t = &proxyTally{ctx: context.WithoutCancel(ctx), res: res, paths: map[string]int{}}
		t.timer = time.AfterFunc(a.window, func() { a.flush(key, t) })
		a.tallies[key] = t
	}
	t.add(p)
	a.mu.Unlock()
}

func (t *proxyTally) add(p string) {
	t.requests++
	if _, seen := t.paths[p]; seen || len(t.paths) < proxyAuditSummaryPaths {
		t.paths[p]++
		return
	}
	t.others++
}

// flush ends one window and writes its summary, unless flushAll took the
// tally first.
func (a *proxyAudit) flush(key proxyAuditKey, t *proxyTally) {
	a.mu.Lock()
	if a.tallies[key] != t {
		a.mu.Unlock()
		return
	}
	delete(a.tallies, key)
	a.flushing.Add(1)
	a.mu.Unlock()
	defer a.flushing.Done()
	a.summarize(t)
}

// flushAll writes every pending summary and records later asset fetches one
// by one, so nothing is left counted once the server stops. It returns once
// every summary is written.
func (a *proxyAudit) flushAll() {
	a.mu.Lock()
	pending := a.tallies
	a.tallies = map[proxyAuditKey]*proxyTally{}
	a.closed = true
	a.mu.Unlock()
	for _, t := range pending {
		t.timer.Stop()
		a.summarize(t)
	}
	a.flushing.Wait()
}

type proxyPathCount struct {
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// summarize records a window's asset fetches. The tally is out of the map by
// now, so no request can still change it.
func (a *proxyAudit) summarize(t *proxyTally) {
	counts := make([]proxyPathCount, 0, len(t.paths))
	for p, n := range t.paths {
		counts = append(counts, proxyPathCount{Path: p, Count: n})
	}
	sort.Slice(counts, func(i, j int) bool { return counts[i].Path < counts[j].Path })
	paths, _ := json.Marshal(counts)
	params := map[string]string{
		"method":   "assets",
		"requests": strconv.Itoa(t.requests),
		"paths":    string(paths),
		"window":   a.window.String(),
	}
	if t.others > 0 {
		params["other_paths_requests"] = strconv.Itoa(t.others)
	}
	a.record(t.ctx, t.res, params)
}

var (
	staticAssetExts = map[string]bool{
		".js": true, ".mjs": true, ".css": true, ".map": true,
		".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".svg": true, ".webp": true, ".avif": true, ".ico": true, ".bmp": true,
		".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".eot": true,
	}
	staticAssetDests = map[string]bool{"script": true, "style": true, "image": true, "font": true}
)

// staticAssetRequest reports a plain fetch of a static file: a GET or HEAD of
// an asset extension, which the browser (when it says) fetched as an asset,
// with no method override.
func staticAssetRequest(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	for _, h := range methodOverrideHeaders {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	if !staticAssetExts[strings.ToLower(path.Ext(stripMatrixParams(r.URL.EscapedPath())))] {
		return false
	}
	dest := r.Header.Get("Sec-Fetch-Dest")
	return dest == "" || staticAssetDests[dest]
}

// queryNames lists a query's parameter names, never their values.
func queryNames(raw string) string {
	if raw == "" {
		return ""
	}
	seen := map[string]bool{}
	var names []string
	for part := range strings.SplitSeq(raw, "&") {
		name, _, _ := strings.Cut(part, "=")
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, auditPathSegment(name, false))
	}
	sort.Strings(names)
	return boundAuditText(strings.Join(names, ","))
}

func stripMatrixParams(p string) string {
	if !strings.Contains(p, ";") {
		return p
	}
	segs := strings.Split(p, "/")
	for i, seg := range segs {
		segs[i], _, _ = strings.Cut(seg, ";")
	}
	return strings.Join(segs, "/")
}
