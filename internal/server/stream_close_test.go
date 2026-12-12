package server

import (
	"errors"
	"testing"

	"github.com/coder/websocket"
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
