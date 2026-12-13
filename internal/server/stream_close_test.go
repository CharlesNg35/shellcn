package server

import (
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestStreamEndStatus(t *testing.T) {
	cases := []struct {
		name         string
		err          error
		shuttingDown bool
		code         websocket.StatusCode
	}{
		{"clean exit", nil, false, websocket.StatusNormalClosure},
		{"handler error", errors.New("dial refused"), false, websocket.StatusInternalError},
		{"invalid input", fmt.Errorf("%w: bad since", plugin.ErrInvalidInput), false, 4400},
		{"not found", fmt.Errorf("%w: no such container", plugin.ErrNotFound), false, 4404},
		{"agent offline", fmt.Errorf("%w: agent gone", plugin.ErrUnavailable), false, websocket.StatusInternalError},
		{"upstream torn down by shutdown", errors.New("remote command exited"), true, websocket.StatusGoingAway},
		{"clean exit during shutdown", nil, true, websocket.StatusGoingAway},
	}
	for _, tc := range cases {
		code, _, _ := streamEndStatus(tc.err, tc.shuttingDown, "r1")
		if code != tc.code {
			t.Errorf("%s: code = %v, want %v", tc.name, code, tc.code)
		}
	}
}

func TestStreamEndStatusHidesInternalErrors(t *testing.T) {
	leaks := []error{
		errors.New("open /var/lib/shellcn/plugins/x.sock: permission denied"),
		errors.New(`dial tcp 10.0.4.7:5432: pq: password authentication failed for user "admin"`),
	}
	for _, err := range leaks {
		code, reason, internal := streamEndStatus(err, false, "r1")
		if code != websocket.StatusInternalError || reason != "Internal Server Error (ref r1)" || !internal {
			t.Errorf("%v: close = %d %q internal=%v", err, code, reason, internal)
		}
	}
	typed := []error{
		fmt.Errorf("%w: the log quota is exhausted", plugin.ErrForbidden),
		fmt.Errorf("%w: agent gone", plugin.ErrUnavailable),
	}
	for _, err := range typed {
		if _, reason, internal := streamEndStatus(err, false, "r1"); internal || reason != plugin.UserMessage(err) {
			t.Errorf("%v: reason %q internal=%v, want the typed message", err, reason, internal)
		}
	}
}
