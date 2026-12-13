package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// defaultLiveRecheck bounds how long an open stream outlives an access change
// that no trigger on this instance saw (another instance, a policy edit).
const defaultLiveRecheck = time.Minute

const accessEndedReason = "Your access to this connection has ended."

// accessEndedStatus is 4000 + 403, which viewers treat as final: retrying a
// stream its user may no longer open cannot succeed.
const accessEndedStatus = websocket.StatusCode(4000 + http.StatusForbidden)

// liveStream is an open stream the core re-authorises when access changes:
// authorisation is otherwise checked only when a stream opens.
type liveStream struct {
	res         resolved
	authSession string
	end         func()
}

type liveStreams struct {
	mu      sync.Mutex
	streams map[*liveStream]struct{}
}

func (l *liveStreams) add(ls *liveStream) func() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.streams == nil {
		l.streams = map[*liveStream]struct{}{}
	}
	l.streams[ls] = struct{}{}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.streams, ls)
	}
}

func (l *liveStreams) matching(match func(*liveStream) bool) []*liveStream {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*liveStream
	for ls := range l.streams {
		if match(ls) {
			out = append(out, ls)
		}
	}
	return out
}

// trackLiveStream registers an open stream and re-checks it every
// LiveRecheckInterval until ctx ends. end must close the stream.
func (s *Server) trackLiveStream(ctx context.Context, res resolved, end func()) func() {
	ls := &liveStream{res: res, end: end}
	if sess, ok := sessionFrom(ctx); ok {
		ls.authSession = sess.ID
	}
	untrack := s.live.add(ls)
	go func() {
		every := s.deps.LiveRecheckInterval
		if every <= 0 {
			every = defaultLiveRecheck
		}
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.recheckStream(context.WithoutCancel(ctx), ls)
			}
		}
	}()
	return untrack
}

// stillAllowed repeats the open-time authorisation with the user, connection
// and grants as they are now. It returns the denial, or a lookup error when the
// answer is unknown and the stream is left alone until the next check.
func (s *Server) stillAllowed(ctx context.Context, res resolved) (denied, lookup error) {
	user, err := s.deps.Store.Users.GetByID(ctx, res.user.ID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: user gone", plugin.ErrForbidden), nil
	} else if err != nil {
		return nil, err
	}
	conn, err := s.deps.Store.Connections.Get(ctx, res.conn.ID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: connection gone", plugin.ErrForbidden), nil
	} else if err != nil {
		return nil, err
	}
	return s.authorize(ctx, user, conn, res.route), nil
}

func (s *Server) recheckStream(ctx context.Context, ls *liveStream) {
	denied, err := s.stillAllowed(ctx, ls.res)
	if err != nil {
		s.deps.Logger.Warn("live stream access recheck failed", "route", ls.res.route.ID, "err", err)
		return
	}
	if denied != nil {
		s.endLiveStream(ctx, ls, denied)
	}
}

func (s *Server) endLiveStream(ctx context.Context, ls *liveStream, err error) {
	s.auditEvent(ctx, ls.res, models.AuditDenied, err)
	ls.end()
}

// recheckLiveAccess re-authorises the matching open streams, ends those whose
// user lost access, and closes the plugin sessions they can no longer use.
func (s *Server) recheckLiveAccess(ctx context.Context, match func(userID, connectionID string) bool) {
	for _, ls := range s.live.matching(func(ls *liveStream) bool { return match(ls.res.user.ID, ls.res.conn.ID) }) {
		s.recheckStream(ctx, ls)
	}
	if s.deps.Sessions == nil {
		return
	}
	for _, key := range s.deps.Sessions.Keys() {
		if match(key.ActorScope, key.ConnectionID) && !s.mayUseConnection(ctx, key) {
			s.deps.Sessions.Close(key)
		}
	}
}

// mayUseConnection is the connection-level part of authorisation: an enabled
// user who owns the connection or holds a grant on it.
func (s *Server) mayUseConnection(ctx context.Context, key session.Key) bool {
	user, err := s.deps.Store.Users.GetByID(ctx, key.ActorScope)
	if err != nil || user.Disabled || len(user.Roles) == 0 {
		return false
	}
	conn, err := s.deps.Store.Connections.Get(ctx, key.ConnectionID)
	if err != nil {
		return false
	}
	if conn.OwnerID == user.ID {
		return true
	}
	_, err = s.deps.Store.Grants.Get(ctx, conn.ID, user.ID)
	return err == nil
}

func (s *Server) recheckUser(ctx context.Context, userID string) {
	s.recheckLiveAccess(ctx, func(u, _ string) bool { return u == userID })
}

func (s *Server) recheckConnection(ctx context.Context, connectionID string) {
	s.recheckLiveAccess(ctx, func(_, c string) bool { return c == connectionID })
}

// endSignedOutStreams ends the streams a browser session opened once that
// session signs out.
func (s *Server) endSignedOutStreams(ctx context.Context, authSession string) {
	if authSession == "" {
		return
	}
	for _, ls := range s.live.matching(func(ls *liveStream) bool { return ls.authSession == authSession }) {
		s.endLiveStream(ctx, ls, fmt.Errorf("%w: signed out", plugin.ErrUnauthorized))
	}
}
