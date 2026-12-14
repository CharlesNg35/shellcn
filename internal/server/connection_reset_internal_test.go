package server

import (
	"testing"

	"github.com/coder/websocket"
)

func TestAStreamEndOverrideKeepsAccessLossAndInternalErrors(t *testing.T) {
	cases := []struct {
		name                  string
		internal, moved, lost bool
		want                  websocket.StatusCode
		wantInternal          bool
	}{
		{"settings moved", false, true, false, websocket.StatusServiceRestart, false},
		{"settings moved and access lost", false, true, true, accessEndedStatus, false},
		{"access lost after an internal error", true, true, true, accessEndedStatus, false},
		{"internal error while settings moved", true, true, false, websocket.StatusInternalError, true},
		{"nothing outside", false, false, false, websocket.StatusNormalClosure, false},
	}
	for _, tc := range cases {
		start := websocket.StatusNormalClosure
		if tc.internal {
			start = websocket.StatusInternalError
		}
		var ended *streamEnd
		if tc.lost {
			ended = &streamEnd{accessEndedStatus, accessEndedReason}
		}
		code, _, internal := overrideStreamEnd(start, "", tc.internal, tc.moved, ended)
		if code != tc.want || internal != tc.wantInternal {
			t.Errorf("%s: got %d internal=%v, want %d internal=%v", tc.name, code, internal, tc.want, tc.wantInternal)
		}
	}
}
