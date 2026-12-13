package plugin

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestErrorForHTTPStatusRoundTripsTheGatewayStatus(t *testing.T) {
	for _, s := range httpStatuses {
		err := ErrorForHTTPStatus(s.status, "upstream said no", nil)
		got, ok := HTTPStatusFor(err)
		if !ok || got != s.status {
			t.Errorf("status %d decodes to %v, which the gateway answers with %d", s.status, err, got)
		}
	}
}

func TestErrorForHTTPStatus(t *testing.T) {
	errQuota := fmt.Errorf("%w: quota", ErrTooLarge)
	cases := []struct {
		status    int
		message   string
		overrides map[int]error
		want      error
		text      string
	}{
		{http.StatusOK, "", nil, nil, ""},
		{http.StatusNotModified, "", nil, nil, ""},
		{http.StatusFound, "", nil, ErrUnavailable, "unavailable: upstream answered with an unexpected redirect (302)"},
		{http.StatusPermanentRedirect, "", nil, ErrUnavailable, "unavailable: upstream answered with an unexpected redirect (308)"},
		{http.StatusSwitchingProtocols, "", nil, ErrUnavailable, "unavailable: upstream returned 101: Switching Protocols"},
		{http.StatusFound, "login", map[int]error{http.StatusFound: ErrForbidden}, ErrForbidden, "forbidden: login"},
		{http.StatusNotFound, "no such index", nil, ErrNotFound, "not found: no such index"},
		{http.StatusConflict, "", nil, ErrConflict, "conflict: Conflict"},
		{http.StatusUnprocessableEntity, "bad field", nil, ErrInvalidInput, "invalid input: bad field"},
		{http.StatusTooManyRequests, "slow down", nil, ErrUnavailable, "unavailable: slow down"},
		{http.StatusTeapot, "", nil, ErrUnavailable, "unavailable: upstream returned 418: I'm a teapot"},
		{http.StatusBadGateway, "boom", nil, ErrUnavailable, "unavailable: upstream returned 502: boom"},
		{http.StatusPaymentRequired, "over quota", map[int]error{http.StatusPaymentRequired: errQuota}, errQuota, "too large: quota: over quota"},
		{http.StatusNotFound, "gone", map[int]error{http.StatusNotFound: ErrInvalidInput}, ErrInvalidInput, "invalid input: gone"},
	}
	for _, tc := range cases {
		err := ErrorForHTTPStatus(tc.status, tc.message, tc.overrides)
		if tc.want == nil {
			if err != nil {
				t.Errorf("%d: got %v, want no error", tc.status, err)
			}
			continue
		}
		if !errors.Is(err, tc.want) || err.Error() != tc.text {
			t.Errorf("%d: got %v, want %q wrapping %v", tc.status, err, tc.text, tc.want)
		}
	}
}

func TestHTTPStatusFor(t *testing.T) {
	cases := map[error]int{
		ErrAlreadyExists:    http.StatusConflict,
		ErrAgentUnavailable: http.StatusServiceUnavailable,
		ErrReadOnly:         http.StatusForbidden,
		ErrInvalidCursor:    http.StatusBadRequest,
	}
	for err, want := range cases {
		if got, ok := HTTPStatusFor(err); !ok || got != want {
			t.Errorf("HTTPStatusFor(%v) = %d, %v; want %d", err, got, ok, want)
		}
	}
	if _, ok := HTTPStatusFor(errors.New("plain")); ok {
		t.Error("an untyped error has no status")
	}
}
