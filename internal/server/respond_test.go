package server

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestWriteErrorAgentUnavailable(t *testing.T) {
	// Mirrors the real chain: an HTTP-client dial failure through a dead tunnel.
	dial := fmt.Errorf("%w: session shutdown", transport.ErrAgentUnavailable)
	err := fmt.Errorf(`Get "http://shellcn-agent.internal/disks": %w`, dial)

	rec := httptest.NewRecorder()
	writeError(rec, nil, err)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status: want 503, got %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "offline") {
		t.Errorf("want a clear offline message, got %s", body)
	}
	if strings.Contains(body, "agent.internal") || strings.Contains(body, "session shutdown") {
		t.Errorf("internal detail leaked to client: %s", body)
	}
}

func TestWriteErrorNotSupportedCarriesMessage(t *testing.T) {
	// ErrNotSupported is a client-actionable state (501), so its message must
	// reach the user rather than the bare "Not Implemented" status text.
	err := fmt.Errorf("%w: this container has no shell (e.g. distroless)", plugin.ErrNotSupported)
	rec := httptest.NewRecorder()
	writeError(rec, nil, err)

	if rec.Code != http.StatusNotImplemented {
		t.Fatalf("status: want 501, got %d", rec.Code)
	}
	if body := rec.Body.String(); !strings.Contains(body, "distroless") {
		t.Errorf("want the plugin message, got %s", body)
	}
}

func TestWriteErrorServerFaultHidesDetail(t *testing.T) {
	// A genuine 500 must not leak its detail.
	rec := httptest.NewRecorder()
	writeError(rec, nil, fmt.Errorf("boom: secret internal detail"))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: want 500, got %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "secret internal detail") {
		t.Errorf("internal detail leaked: %s", body)
	}
}

func TestWriteErrorContextCanceledIsClientClosed(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, nil, fmt.Errorf("upstream request: %w", context.Canceled))

	if rec.Code != statusClientClosedRequest {
		t.Fatalf("status: want %d, got %d", statusClientClosedRequest, rec.Code)
	}
}

// A plugin whose own session closed mid-request classifies the cancellation;
// that is the target being unavailable, not the client hanging up.
func TestWriteErrorClassifiedCancelKeepsThePluginStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, nil, fmt.Errorf("%w: %w", plugin.ErrUnavailable, context.Canceled))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status: want %d, got %d", http.StatusServiceUnavailable, rec.Code)
	}
}

func TestWriteErrorDeadlineExceededIsGatewayTimeout(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, nil, fmt.Errorf("upstream request: %w", context.DeadlineExceeded))

	if rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("status: want 504, got %d", rec.Code)
	}
	if body := rec.Body.String(); strings.Contains(body, "upstream request") {
		t.Errorf("timeout detail leaked: %s", body)
	}
}

// A failed lookup names the gateway's own resolver; the client sees only the
// name it asked for, whether the cause stayed in the chain or was flattened
// into text.
func TestWriteErrorDropsTheResolverAddress(t *testing.T) {
	dns := &net.DNSError{Err: "no such host", Name: "db.internal", Server: "10.0.0.2:53", IsNotFound: true}
	for _, err := range []error{
		fmt.Errorf("%w: dial tcp: %w", plugin.ErrUnavailable, dns),
		fmt.Errorf("%w: %v", plugin.ErrUnavailable, dns), //nolint:errorlint // exercises a cause flattened into text
	} {
		rec := httptest.NewRecorder()
		writeError(rec, nil, err)
		body := rec.Body.String()
		if rec.Code != http.StatusServiceUnavailable || strings.Contains(body, "10.0.0.2") || !strings.Contains(body, "lookup db.internal: no such host") {
			t.Errorf("status %d body %s", rec.Code, body)
		}
	}
}

func TestWriteErrorAnOverLongKeyIsABadRequest(t *testing.T) {
	st, err := store.Open(store.Config{Driver: store.DriverSQLite, DSN: filepath.Join(t.TempDir(), "s.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	err = st.AIProviders.Create(context.Background(), &models.AIProviderConfig{
		ID: "p1", OwnerID: "u1", Kind: models.AIProviderOpenAI, Name: strings.Repeat("n", 192),
	})
	rec := httptest.NewRecorder()
	writeError(rec, nil, err)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "longer than 191 characters") {
		t.Fatalf("want 400 naming the limit, got %d %s", rec.Code, rec.Body.String())
	}
}
