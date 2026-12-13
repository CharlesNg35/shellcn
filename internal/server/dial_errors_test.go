package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/connerr"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Built-in plugins wrap a failed dial as "%w: <step>: %w" over ErrUnavailable,
// so the same failure answers with the same status, cause and text whichever
// plugin dialled.
func TestBuiltInDialErrorsAnswerConsistently(t *testing.T) {
	refused := closedPortAddr(t)
	expired, cancelExpired := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancelExpired()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	var dialer net.Dialer
	resolver := &net.Resolver{PreferGo: true}
	dial := func(ctx context.Context, addr string) error {
		conn, err := dialer.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			t.Fatalf("dial %s succeeded", addr)
		}
		return err
	}
	lookup := func(ctx context.Context) error {
		_, err := resolver.LookupHost(ctx, "db.shellcn.invalid")
		if err == nil {
			t.Fatal("lookup succeeded")
		}
		return err
	}

	tests := []struct {
		name   string
		cause  error
		status int
		reason connerr.Cause
		text   string
	}{
		{"refused", dial(context.Background(), refused), http.StatusServiceUnavailable, connerr.Refused, "dial target: dial tcp " + refused + ": connect: connection refused"},
		{"deadline while dialling", dial(expired, refused), http.StatusGatewayTimeout, connerr.Timeout, http.StatusText(http.StatusGatewayTimeout)},
		{"deadline while resolving", lookup(expired), http.StatusGatewayTimeout, connerr.Timeout, http.StatusText(http.StatusGatewayTimeout)},
		{"plugin-side cancellation", dial(canceled, refused), http.StatusServiceUnavailable, connerr.Unknown, "dial target: dial tcp " + refused + ": operation was canceled"},
		{"resolver read timeout", &net.DNSError{Err: "i/o timeout", Name: "db", Server: "127.0.0.11:53", IsTimeout: true}, http.StatusServiceUnavailable, connerr.Timeout, "dial target: lookup db: i/o timeout"},
		{"agent offline", transport.ErrAgentUnavailable, http.StatusServiceUnavailable, connerr.Unknown, plugin.AgentOfflineMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			writeError(rec, nil, fmt.Errorf("%w: dial target: %w", plugin.ErrUnavailable, tt.cause))

			var env errorEnvelope
			if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
				t.Fatalf("decode %q: %v", rec.Body.String(), err)
			}
			if rec.Code != tt.status || env.Error != tt.text || env.Cause != tt.reason {
				t.Fatalf("got %d %q cause %q, want %d %q cause %q", rec.Code, env.Error, env.Cause, tt.status, tt.text, tt.reason)
			}
			if strings.Contains(env.Error, "127.0.0.11") {
				t.Fatalf("resolver address leaked: %q", env.Error)
			}
		})
	}
}

func closedPortAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}
