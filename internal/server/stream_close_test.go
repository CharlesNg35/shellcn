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
		code, _ := streamEndStatus(tc.err, tc.shuttingDown)
		if code != tc.code {
			t.Errorf("%s: code = %v, want %v", tc.name, code, tc.code)
		}
	}
}
