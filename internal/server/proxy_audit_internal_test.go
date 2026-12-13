package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
)

func TestAuditProxyPathRedactsSecretsAndKeepsReadablePaths(t *testing.T) {
	cases := map[string]string{
		"/reset/a8F3kQ9zL2mN7pR4tV6wX1yB/confirm":                     "/reset/[redacted]/confirm",
		"/app;jsessionid=1A2B3C4D5E6F7A8B9C0D1E2F3A4B5C6D/home":       "/app/home",
		"/login.jsp;jsessionid=1A2B3C4D5E6F7A8B9C0D1E2F3A4B5C6D":      "/login.jsp",
		"/dl/c2VjcmV0LXRva2Vu%2FLXZhbHVlLWhlcm%2FUrL2Jhc2U2NA==/file": "/dl/[redacted]/file",
		"/api/key/a1b2c3d4e5f6a7b8":                                   "/api/key/[redacted]",
		"/t/xox" + "b-1234:Zq8sKd93LmPq0aXv":                          "/t/[redacted]",
		"/s/eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl":        "/s/[redacted]",
		"/s/3f2c9a1e-7b4d-4e8a-9c1f-2d6b8e0a4f7c/view":                "/s/[redacted]/view",
		"/share/QmFzZTY0VG9rZW5XaXRoTm9EaWdpdHNJbkl0":                 "/share/[redacted]",
		"/assets/HomeView-COpUkYQk.js":                                "/assets/HomeView-COpUkYQk.js",
		"/static/js/main.4f9a1c2e.chunk.js":                           "/static/js/main.4f9a1c2e.chunk.js",
		"/api/v1/items/42":                                            "/api/v1/items/42",
		"/settings/kubernetes-overview/administration":                "/settings/kubernetes-overview/administration",
		"/api/getUserProfile":                                         "/api/getUserProfile",
	}
	// Built at run time so the fixture never reads as a real Slack token.
	cases["/hook/"+"xox"+"b-123456789012-1234567890123-AbCdEfGhIjKlMnOpQrStUvWx"] = "/hook/[redacted]"
	for in, want := range cases {
		if got := auditProxyPath(in); got != want {
			t.Errorf("auditProxyPath(%q) = %q, want %q", in, got, want)
		}
	}
	long := "/" + strings.Repeat("a/", 400)
	if got := auditProxyPath(long); len([]rune(got)) != proxyAuditPathLimit+1 {
		t.Errorf("long path kept %d runes, want %d", len([]rune(got)), proxyAuditPathLimit+1)
	}
}

// The server closes the store right after flushAll returns, so a summary whose
// window ended a moment earlier must be written by then too.
func TestFlushAllWaitsForASummaryBeingWritten(t *testing.T) {
	writing, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	a := newProxyAudit(time.Millisecond, func(context.Context, resolved, map[string]string) {
		once.Do(func() { close(writing) })
		<-release
	})
	res := resolved{user: models.User{ID: "u"}, conn: models.Connection{ID: "c"}}
	a.request(context.Background(), res, httptest.NewRequest("GET", "/app.css", nil))
	<-writing
	done := make(chan struct{})
	go func() { a.flushAll(); close(done) }()
	select {
	case <-done:
		t.Fatal("flushAll returned while a window summary was still being written")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	<-done
}
