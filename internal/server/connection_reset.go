package server

import (
	"sync/atomic"

	"github.com/coder/websocket"
)

// resetConnectionSessions closes a connection's live sessions and streams
// after a change to how it is reached. Streams end with a retryable close, so
// viewers reconnect with the new settings instead of reporting a lost
// connection, and a reconnect the new settings refuse is refused at open.
func (s *Server) resetConnectionSessions(connID string) {
	v, _ := s.settingsGen.LoadOrStore(connID, new(atomic.Uint64))
	v.(*atomic.Uint64).Add(1)
	s.restartConnectionStreams(connID)
	s.deps.Sessions.CloseConnection(connID)
}

func (s *Server) settingsGeneration(connID string) uint64 {
	if v, ok := s.settingsGen.Load(connID); ok {
		return v.(*atomic.Uint64).Load()
	}
	return 0
}

const settingsChangedReason = "The connection settings changed. Reconnecting with the new settings."

// overrideStreamEnd picks what a stream's close says when something outside
// it ended it. Access loss wins: a settings restart would be retried into a
// refusal. A settings restart never hides an internal error, which must still
// be logged and audited.
func overrideStreamEnd(code websocket.StatusCode, reason string, internal, settingsMoved bool, accessEnded *streamEnd) (websocket.StatusCode, string, bool) {
	if accessEnded != nil {
		return accessEnded.code, accessEnded.reason, false
	}
	if settingsMoved && !internal {
		return websocket.StatusServiceRestart, settingsChangedReason, false
	}
	return code, reason, internal
}
