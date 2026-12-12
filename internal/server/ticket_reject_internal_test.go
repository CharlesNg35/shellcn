package server

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
)

func TestRejectTicketStatus(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"invalid ticket", auth.ErrTicketInvalid, http.StatusUnauthorized},
		{"store busy", fmt.Errorf("%w: %w", auth.ErrTicketUnavailable, errors.New("database is locked")), http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var audited error
			rec := httptest.NewRecorder()
			(&Server{}).rejectTicket(rec, tc.err, func(err error) { audited = err })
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
