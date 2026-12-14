// Package pvefake is a small, deterministic Proxmox VE API for plugin tests
// and the live e2e harness: one node "pve" with a running VM, a VM template, a
// stopped container, storage, a backup, a snapshot, tasks, and RRD history.
// Metrics are pure functions of the clock, so a test can predict every value
// and a live run sees plausible, moving charts. Mutations answer with a task
// UPID and are recorded for assertions.
package pvefake

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

const api = "/api2/json"

// UPID is the task id every mutation returns.
const UPID = "UPID:pve:00001234:0AB12345:65000000:qmclone:100:root@pam:"

// Call is one mutating request the server received.
type Call struct {
	Method string
	Path   string
	Body   json.RawMessage
}

// Server serves the fake API. Override any endpoint with Handle.
type Server struct {
	now       func() time.Time
	defaults  *http.ServeMux
	overrides *http.ServeMux
	mu        sync.Mutex
	calls     []Call
	consoles  tickets
}

// Option configures a Server.
type Option func(*Server)

// WithClock fixes the time the metrics and task timestamps derive from.
func WithClock(now func() time.Time) Option { return func(s *Server) { s.now = now } }

// New returns a server with the default cluster.
func New(opts ...Option) *Server {
	s := &Server{now: time.Now, defaults: http.NewServeMux(), overrides: http.NewServeMux()}
	for _, o := range opts {
		o(s)
	}
	s.routes()
	return s
}

// Handle replaces the default answer for pattern, an http.ServeMux pattern
// relative to /api2/json such as "GET /nodes/{node}/status".
func (s *Server) Handle(pattern string, h http.HandlerFunc) {
	s.overrides.HandleFunc(prefixed(pattern), h)
}

// Calls returns the mutating requests received so far, oldest first.
func (s *Server) Calls() []Call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Call(nil), s.calls...)
}

// Body returns the body of the last method request to path (relative to
// /api2/json), and whether there was one.
func (s *Server) Body(method, path string) (json.RawMessage, bool) {
	calls := s.Calls()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Method == method && calls[i].Path == api+path {
			return calls[i].Body, true
		}
	}
	return nil, false
}

// CallsPath lists the recorded calls, for a test that drives the fake from
// outside its process (the live harness). It is outside the PVE API.
const CallsPath = "/_fake/calls"

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == CallsPath {
		s.writeCalls(w)
		return
	}
	if r.Method != http.MethodGet && r.URL.Path != api+"/access/ticket" {
		body, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		s.calls = append(s.calls, Call{Method: r.Method, Path: r.URL.Path, Body: body})
		s.mu.Unlock()
	}
	for _, mux := range []*http.ServeMux{s.overrides, s.defaults} {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
	}
	if r.Method == http.MethodGet {
		Write(w, nil)
		return
	}
	Write(w, UPID)
}

// JSON answers with a literal {"data": ...} body.
func JSON(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}
}

// Write answers with data wrapped the way PVE wraps every response.
func Write(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
}

func prefixed(pattern string) string {
	if method, path, ok := strings.Cut(pattern, " "); ok {
		return method + " " + api + path
	}
	return api + pattern
}

// wave is a deterministic, smooth signal in [mid-amp, mid+amp] with period p.
func wave(t time.Time, mid, amp float64, p time.Duration) float64 {
	return mid + amp*math.Sin(2*math.Pi*seconds(t)/p.Seconds())
}

// counter integrates wave, so the per-second rate derived from two samples of
// a counter matches the wave the RRD history reports for the same moment.
func counter(t time.Time, mid, amp float64, p time.Duration) int64 {
	sec := seconds(t)
	period := p.Seconds()
	return int64(mid*sec - amp*period/(2*math.Pi)*math.Cos(2*math.Pi*sec/period) + amp*period)
}

func seconds(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

func (s *Server) writeCalls(w http.ResponseWriter) {
	type call struct{ Method, Path, Body string }
	calls := s.Calls()
	out := make([]call, 0, len(calls))
	for _, c := range calls {
		out = append(out, call{Method: c.Method, Path: c.Path, Body: string(c.Body)})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
