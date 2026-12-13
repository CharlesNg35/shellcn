package server

import "github.com/charlesng35/shellcn/internal/session"

// releaseIdleFor drops the upstream connections a user's live sessions keep
// ready ahead of use; called whenever that user's access may have changed.
func (s *Server) releaseIdleFor(userID string) {
	if s.deps.Sessions == nil || userID == "" {
		return
	}
	s.deps.Sessions.ReleaseIdle(func(k session.Key) bool { return k.ActorScope == userID })
}

// releaseIdleOnConnection does the same for everyone on one connection.
func (s *Server) releaseIdleOnConnection(connectionID string) {
	if s.deps.Sessions == nil {
		return
	}
	s.deps.Sessions.ReleaseIdle(func(k session.Key) bool { return k.ConnectionID == connectionID })
}

// releaseAllIdle does it for every live session: a changed credential can sit
// behind any connection.
func (s *Server) releaseAllIdle() {
	if s.deps.Sessions == nil {
		return
	}
	s.deps.Sessions.ReleaseIdle(func(session.Key) bool { return true })
}
