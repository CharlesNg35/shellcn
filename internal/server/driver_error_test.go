package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A database read that times out or is cancelled stays a readable 503: the
// context error in the driver's chain must not turn it into a bare 504/499
// with a server error log.
func TestDriverErrorsKeepTheirStatus(t *testing.T) {
	for name, cause := range map[string]error{
		"timeout":   fmt.Errorf("timeout: %w", context.DeadlineExceeded),
		"cancelled": fmt.Errorf("query: %w", context.Canceled),
	} {
		var logs bytes.Buffer
		rec := httptest.NewRecorder()
		writeError(rec, slog.New(slog.NewTextHandler(&logs, nil)), sqldb.DriverError(plugin.ErrUnavailable, cause, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s: status %d, want 503", name, rec.Code)
		}
		var env errorEnvelope
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if !strings.Contains(env.Error, cause.Error()) {
			t.Errorf("%s: message %q, want the cause", name, env.Error)
		}
		if logs.Len() != 0 {
			t.Errorf("%s: logged %q", name, logs.String())
		}
	}
}
