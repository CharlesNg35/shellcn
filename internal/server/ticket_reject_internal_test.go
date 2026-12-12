package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
)

func TestRejectTicketStatus(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		want    int
		outcome models.AuditResult
	}{
		{"invalid ticket", auth.ErrTicketInvalid, http.StatusUnauthorized, models.AuditDenied},
		{"store busy", fmt.Errorf("%w: %w", auth.ErrTicketUnavailable, errors.New("database is locked")), http.StatusServiceUnavailable, models.AuditError},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var audited error
			var outcome models.AuditResult
			rec := httptest.NewRecorder()
			(&Server{}).rejectTicket(rec, tc.err, func(o models.AuditResult, err error) { outcome, audited = o, err })
			if outcome != tc.outcome {
				t.Fatalf("audit outcome = %q, want %q", outcome, tc.outcome)
			}
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if !errors.Is(audited, tc.err) {
				t.Fatalf("audited %v, want %v", audited, tc.err)
			}
			if body := rec.Body.String(); tc.want == http.StatusServiceUnavailable && strings.Contains(body, "locked") {
				t.Fatalf("store detail leaked: %s", body)
			}
		})
	}
}
