package server

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/policy"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// defaultLiveRecheck bounds how long an open stream outlives an access change
// that no trigger on this instance saw (another instance, a policy edit).
const defaultLiveRecheck = time.Minute

// maxLookupFailures is how many periodic checks in a row may fail to read the
// store before a stream is ended anyway: one blip (a database failover) must not
// cut every terminal, but an outage must not keep streams unchecked for ever.
const maxLookupFailures = 5

// defaultLiveRecheckTimeout bounds one recheck (a sweep or a triggered check)
// so a store read that never returns cannot stall enforcement for everyone.
const defaultLiveRecheckTimeout = 10 * time.Second

const accessEndedReason = "Your access to this connection has ended."

// accessEndedStatus is 4000 + 403, which viewers treat as final: retrying a
// stream its user may no longer open cannot succeed.
const accessEndedStatus = websocket.StatusCode(4000 + http.StatusForbidden)

const (
	sessionExpiredReason = "Your session has expired. Sign in again to reconnect."
	signedOutReason      = "Your session has ended. Sign in again to reconnect."
)

// signInEndedStatus is 4000 + 401: the browser session that opened the stream
// ended (it expired, signed out, or a password change replaced it), so only
// signing in again can reopen it. Losing permission is 4403 instead.
const signInEndedStatus = websocket.StatusCode(4000 + http.StatusUnauthorized)

var (
	errSessionExpired  = fmt.Errorf("%w: session expired", plugin.ErrUnauthorized)
	errSignedOut       = fmt.Errorf("%w: signed out", plugin.ErrUnauthorized)
	errPasswordChanged = fmt.Errorf("%w: password changed", plugin.ErrUnauthorized)
)

// streamEnd is the close a stream ended from outside sends.
type streamEnd struct {
	code   websocket.StatusCode
	reason string
}

func accessEnd(err error) streamEnd {
	switch {
	case errors.Is(err, errSessionExpired):
		return streamEnd{signInEndedStatus, sessionExpiredReason}
	case errors.Is(err, plugin.ErrUnauthorized):
		return streamEnd{signInEndedStatus, signedOutReason}
	}
	return streamEnd{accessEndedStatus, accessEndedReason}
}

// endResult is how the end of a stream is audited: a browser session that
// ended (expired, signed out, replaced by a password change) refused nothing,
// so only a lost permission or credential is a denial. The error names which.
func endResult(err error) models.AuditResult {
	if errors.Is(err, plugin.ErrUnauthorized) {
		return models.AuditEnded
	}
	return models.AuditDenied
}

// checkMode says what a recheck does when the store cannot answer. A periodic
// check fails open up to maxLookupFailures; a check an admin action triggered
// fails closed, since that action has just changed who may use what.
type checkMode int

const (
	periodicCheck checkMode = iota
	triggeredCheck
)

// liveStream is an open stream the core re-authorises when access changes:
// authorisation is otherwise checked only when a stream opens.
type liveStream struct {
	res resolved
	// credentials are the reusable credentials the connection signed in with
	// when the stream opened; their owner must still be allowed to use them.
	credentials    []string
	authSession    string
	sessionVersion int
	sessionExpiry  time.Time
	close          func(streamEnd)
	restart        func()
	ended          sync.Once
	lookupFailures atomic.Int32
}

// finish ends the stream once, with one denied audit row however many checks
// reach the same verdict.
func (s *Server) finish(ctx context.Context, ls *liveStream, err error) {
	ls.ended.Do(func() {
		s.auditEvent(ctx, ls.res, endResult(err), err)
		ls.close(accessEnd(err))
	})
}

type liveStreams struct {
	mu      sync.Mutex
	streams map[*liveStream]struct{}
	// sessions are the plugin sessions signed in with a reusable credential.
	// Every route reuses such a session without signing in again, so the
	// sweep must recheck them as it does streams.
	sessions   map[session.Key]*sweptSession
	generation uint64
	// idle is closed when the last stream and session leave, which stops the
	// sweeper; it is nil while no sweeper runs.
	idle chan struct{}
}

type sweptSession struct {
	added          uint64
	lookupFailures int
}

// add registers a stream. A non-nil idle means the caller must start a sweeper
// that runs until idle closes.
func (l *liveStreams) add(ls *liveStream) (untrack func(), idle chan struct{}) {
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
		l.idleIfEmptyLocked()
	}, l.startSweeperLocked()
}

func (l *liveStreams) startSweeperLocked() chan struct{} {
	if l.idle != nil {
		return nil
	}
	l.idle = make(chan struct{})
	return l.idle
}

func (l *liveStreams) idleIfEmptyLocked() {
	if len(l.streams) == 0 && len(l.sessions) == 0 && l.idle != nil {
		close(l.idle)
		l.idle = nil
	}
}

// touchSession reports whether key is tracked, marking it as just acquired: a
// session that idled out and was acquired again between a sweep's listing and
// its pruning must not be dropped from the sweep.
func (l *liveStreams) touchSession(key session.Key) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	ss, ok := l.sessions[key]
	if ok {
		l.generation++
		ss.added = l.generation
	}
	return ok
}

// addSession registers a credentialed plugin session; a non-nil idle means
// the caller must start a sweeper.
func (l *liveStreams) addSession(key session.Key) (idle chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sessions == nil {
		l.sessions = map[session.Key]*sweptSession{}
	}
	if _, ok := l.sessions[key]; !ok {
		l.generation++
		l.sessions[key] = &sweptSession{added: l.generation}
	}
	return l.startSweeperLocked()
}

// sweptSessions returns the tracked sessions still open, dropping those that
// closed. open is read after the generation is taken, so a session added
// since is kept even though open does not list it.
func (l *liveStreams) sweptSessions(open func() []session.Key) []session.Key {
	l.mu.Lock()
	since := l.generation
	l.mu.Unlock()
	live := map[session.Key]bool{}
	for _, k := range open() {
		live[k] = true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	var keys []session.Key
	for k, ss := range l.sessions {
		switch {
		case live[k]:
			keys = append(keys, k)
		case ss.added <= since:
			delete(l.sessions, k)
		}
	}
	l.idleIfEmptyLocked()
	return keys
}

// sessionLookupFailed counts a failed periodic check of a session and reports
// whether it has failed too often to stay open.
func (l *liveStreams) sessionLookupFailed(key session.Key, failed bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	ss, ok := l.sessions[key]
	if !ok {
		return false
	}
	if !failed {
		ss.lookupFailures = 0
		return false
	}
	ss.lookupFailures++
	return ss.lookupFailures >= maxLookupFailures
}

func (l *liveStreams) forgetSession(key session.Key) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.sessions, key)
	l.idleIfEmptyLocked()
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

func (l *liveStreams) all() []*liveStream {
	return l.matching(func(*liveStream) bool { return true })
}

// trackLiveStream registers an open stream and checks it once at once, since
// access may have changed between authorisation and the stream going live.
// closeStream must close the stream with the given end, restartStream as a
// settings restart the client retries. settings is the connection's settings
// generation read before its session was resolved. A stream opened by a
// browser session ends when that session expires.
func (s *Server) trackLiveStream(ctx context.Context, res resolved, settings uint64, closeStream func(streamEnd), restartStream func()) func() {
	ls := &liveStream{res: res, close: closeStream, restart: restartStream, credentials: s.credentialRefs(res.conn)}
	if sess, ok := sessionFrom(ctx); ok {
		ls.authSession = sess.ID
		ls.sessionVersion = sess.SessionVersion
		ls.sessionExpiry = sess.ExpiresAt
	}
	untrack, idle := s.live.add(ls)
	if idle != nil {
		go s.sweepLiveStreams(idle)
	}
	// A reset bumps the generation before it scans the registry, so a stream
	// registered after that scan sees the bump here. The save's access check
	// missed it too, so a user the save took access from is told so.
	if s.settingsGeneration(res.conn.ID) != settings {
		if denied := s.accessVerdictAtOpen(ctx, res); denied != nil {
			s.finish(ctx, ls, denied)
		} else {
			ls.ended.Do(ls.restart)
		}
	}
	var expiry *time.Timer
	if !ls.sessionExpiry.IsZero() {
		bg := context.WithoutCancel(ctx)
		expiry = time.AfterFunc(time.Until(ls.sessionExpiry), func() { s.finish(bg, ls, errSessionExpired) })
	}
	go s.recheckStreams(context.WithoutCancel(ctx), []*liveStream{ls}, periodicCheck)
	return func() {
		if expiry != nil {
			expiry.Stop()
		}
		untrack()
	}
}

func (s *Server) liveRecheckInterval() time.Duration {
	if s.deps.LiveRecheckInterval > 0 {
		return s.deps.LiveRecheckInterval
	}
	return defaultLiveRecheck
}

// sweepLiveStreams re-checks every open stream about once per interval, with
// jitter so instances started together do not query in step. It stops once no
// stream is left and the next registration starts another.
func (s *Server) sweepLiveStreams(idle <-chan struct{}) {
	for {
		every := s.liveRecheckInterval()
		tick := time.NewTimer(every - every/10 + time.Duration(rand.Int64N(int64(every/5)+1)))
		select {
		case <-idle:
			tick.Stop()
			return
		case <-tick.C:
			s.recheckStreams(context.Background(), s.live.all(), periodicCheck)
			s.recheckSweptSessions(context.Background())
		}
	}
}

func (s *Server) liveRecheckTimeout() time.Duration {
	if s.deps.LiveRecheckTimeout > 0 {
		return s.deps.LiveRecheckTimeout
	}
	return defaultLiveRecheckTimeout
}

// accessLookup caches the store reads of one recheck, so a batch costs one
// user, connection and grant read per distinct key rather than per stream.
// Every read is bounded by the per-read timeout and by the recheck's deadline,
// and one that runs out counts as a failed read.
type accessLookup struct {
	s           *Server
	read        time.Duration
	users       map[string]lookupResult[models.User]
	conns       map[string]lookupResult[models.Connection]
	grants      map[[2]string]lookupResult[*models.Grant]
	credentials map[[2]string]lookupResult[bool]
	signOuts    map[string]lookupResult[bool]
}

type lookupResult[T any] struct {
	value T
	err   error
}

func newAccessLookup(s *Server) *accessLookup {
	return &accessLookup{
		s:      s,
		read:   s.liveRecheckTimeout() / 3,
		users:  map[string]lookupResult[models.User]{},
		conns:  map[string]lookupResult[models.Connection]{},
		grants: map[[2]string]lookupResult[*models.Grant]{},

		credentials: map[[2]string]lookupResult[bool]{},
		signOuts:    map[string]lookupResult[bool]{},
	}
}

func (s *Server) credentialRefs(conn models.Connection) []string {
	if s.deps.Connections == nil {
		return nil
	}
	return s.deps.Connections.CredentialRefs(conn)
}

// credentialUsable reports whether owner may still use the credential; an
// error means the store did not answer.
func (a *accessLookup) credentialUsable(ctx context.Context, owner, credentialID string) (bool, error) {
	return cached(ctx, a.read, a.credentials, [2]string{owner, credentialID}, func(ctx context.Context) (bool, error) {
		err := a.s.deps.Credentials.EnsureUsable(ctx, owner, credentialID)
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, models.ErrForbidden), errors.Is(err, store.ErrNotFound):
			return false, nil
		default:
			return false, err
		}
	})
}

// lostCredential names the first of credentials the connection's owner may no
// longer use, or "" when every one is still theirs.
func (a *accessLookup) lostCredential(ctx context.Context, owner string, credentials []string) (string, error) {
	if a.s.deps.Credentials == nil {
		return "", nil
	}
	for _, id := range credentials {
		ok, err := a.credentialUsable(ctx, owner, id)
		if err != nil {
			return "", err
		}
		if !ok {
			return id, nil
		}
	}
	return "", nil
}

var errCredentialLost = fmt.Errorf("%w: the credential this connection signs in with is no longer available to its owner", plugin.ErrForbidden)

func cached[K comparable, T any](ctx context.Context, read time.Duration, m map[K]lookupResult[T], key K, load func(context.Context) (T, error)) (T, error) {
	if r, ok := m[key]; ok {
		return r.value, r.err
	}
	v, err := bounded(ctx, read, load)
	m[key] = lookupResult[T]{v, err}
	return v, err
}

// bounded returns when load does or when the deadline passes, whichever is
// first: a read that ignores its context is left to finish on its own. No read
// starts once the check's deadline has passed, so a stuck store holds at most
// about three reads per check rather than one per key.
func bounded[T any](ctx context.Context, d time.Duration, load func(context.Context) (T, error)) (T, error) {
	if err := ctx.Err(); err != nil {
		var zero T
		return zero, fmt.Errorf("store read: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	done := make(chan lookupResult[T], 1)
	go func() {
		v, err := load(ctx)
		done <- lookupResult[T]{v, err}
	}()
	select {
	case r := <-done:
		return r.value, r.err
	case <-ctx.Done():
		var zero T
		return zero, fmt.Errorf("store read: %w", ctx.Err())
	}
}

func (a *accessLookup) signedOut(ctx context.Context, authSession string) (bool, error) {
	digest := auth.SessionDigest(authSession)
	return cached(ctx, a.read, a.signOuts, digest, func(ctx context.Context) (bool, error) {
		return a.s.deps.SessionMgr.RevokedDigest(ctx, digest)
	})
}

func (a *accessLookup) user(ctx context.Context, id string) (models.User, error) {
	return cached(ctx, a.read, a.users, id, func(ctx context.Context) (models.User, error) {
		return a.s.deps.Store.Users.GetByID(ctx, id)
	})
}

func (a *accessLookup) conn(ctx context.Context, id string) (models.Connection, error) {
	return cached(ctx, a.read, a.conns, id, func(ctx context.Context) (models.Connection, error) {
		return a.s.deps.Store.Connections.Get(ctx, id)
	})
}

// grant is nil when the user holds none; an error means the store did not answer.
func (a *accessLookup) grant(ctx context.Context, connID, userID string) (*models.Grant, error) {
	return cached(ctx, a.read, a.grants, [2]string{connID, userID}, func(ctx context.Context) (*models.Grant, error) {
		g, err := a.s.deps.Store.Grants.Get(ctx, connID, userID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &g, nil
	})
}

// verdict repeats the open-time authorisation for a stream with the user,
// connection, grant and session version as they are now. It returns the
// denial, or a lookup error when the store could not answer.
func (a *accessLookup) verdict(ctx context.Context, ls *liveStream) (denied, lookup error) {
	user, err := a.user(ctx, ls.res.user.ID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: user gone", plugin.ErrForbidden), nil
	} else if err != nil {
		return nil, err
	}
	if !ls.sessionExpiry.IsZero() && !time.Now().Before(ls.sessionExpiry) {
		return errSessionExpired, nil
	}
	// A stream can register just after its browser session signed out, too late
	// for the sign-out to find it, so the check itself looks at the session.
	if ls.authSession != "" && a.s.deps.SessionMgr != nil {
		// A store that cannot answer is a failed lookup, which a periodic
		// check tolerates a few times, not a sign-out.
		revoked, err := a.signedOut(ctx, ls.authSession)
		if err != nil {
			return nil, err
		}
		if revoked {
			return errSignedOut, nil
		}
	}
	if ls.authSession != "" && user.SessionVersion != ls.sessionVersion {
		return errPasswordChanged, nil
	}
	conn, err := a.conn(ctx, ls.res.conn.ID)
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("%w: connection gone", plugin.ErrForbidden), nil
	} else if err != nil {
		return nil, err
	}
	in := policy.AccessInput{
		User: user, Permission: ls.res.route.Permission, Risk: ls.res.route.Risk,
		ConnectionID: conn.ID, OwnerID: conn.OwnerID,
	}
	if conn.OwnerID != user.ID {
		g, err := a.grant(ctx, conn.ID, user.ID)
		if err != nil {
			return nil, err
		}
		if g != nil {
			in.HasGrant, in.GrantAccess = true, g.Access
		}
	}
	if err := a.s.deps.Policy.Authorize(in); err != nil {
		return err, nil
	}
	lost, err := a.lostCredential(ctx, conn.OwnerID, ls.credentials)
	if err != nil {
		return nil, err
	}
	if lost != "" {
		return errCredentialLost, nil
	}
	return nil, nil
}

// recheckStreams ends the streams that lost access, then closes the plugin
// sessions those users can no longer use. A stream's socket is accepted before
// its plugin session is acquired, so a revoke's own session scan can run before
// that session exists; only the stream's check, once it registers, sees it.
func (s *Server) recheckStreams(ctx context.Context, streams []*liveStream, mode checkMode) {
	lookup := newAccessLookup(s)
	checkCtx, cancel := context.WithTimeout(ctx, s.liveRecheckTimeout())
	defer cancel()
	lost := map[session.Key]bool{}
	defer func() {
		if len(lost) > 0 {
			s.closeLostSessions(ctx, func(u, c string) bool { return lost[session.Key{ConnectionID: c, ActorScope: u}] })
		}
	}()
	for _, ls := range streams {
		denied, err := lookup.verdict(checkCtx, ls)
		switch {
		case denied != nil:
			s.finish(ctx, ls, denied)
			lost[session.Key{ConnectionID: ls.res.conn.ID, ActorScope: ls.res.user.ID}] = true
		case err == nil:
			ls.lookupFailures.Store(0)
		case mode == triggeredCheck || ls.lookupFailures.Add(1) >= maxLookupFailures:
			s.finish(ctx, ls, fmt.Errorf("%w: access could not be verified: %w", plugin.ErrForbidden, err))
			lost[session.Key{ConnectionID: ls.res.conn.ID, ActorScope: ls.res.user.ID}] = true
		default:
			s.deps.Logger.Warn("live stream access recheck failed", "route", ls.res.route.ID, "err", err)
		}
	}
}

// recheckLiveAccess re-authorises the matching open streams, ends those whose
// user lost access, and closes the plugin sessions they can no longer use. An
// admin action triggers it, so it fails closed when the store cannot answer.
func (s *Server) recheckLiveAccess(ctx context.Context, match func(userID, connectionID string) bool) {
	s.recheckStreams(ctx, s.live.matching(func(ls *liveStream) bool { return match(ls.res.user.ID, ls.res.conn.ID) }), triggeredCheck)
	s.closeLostSessions(ctx, match)
}

// closeLostSessions closes the matching plugin sessions whose user may no
// longer use their connection.
func (s *Server) closeLostSessions(ctx context.Context, match func(userID, connectionID string) bool) {
	if s.deps.Sessions == nil {
		return
	}
	lookup := newAccessLookup(s)
	checkCtx, cancel := context.WithTimeout(ctx, s.liveRecheckTimeout())
	defer cancel()
	for _, key := range s.deps.Sessions.Keys() {
		if match(key.ActorScope, key.ConnectionID) && !lookup.mayUseConnection(checkCtx, key) {
			s.deps.Sessions.Close(key)
		}
	}
}

// trackCredentialedSession puts a plugin session that signed in with a
// reusable credential under the periodic sweep.
func (s *Server) trackCredentialedSession(res resolved) {
	key := session.Key{ConnectionID: res.conn.ID, ActorScope: res.user.ID}
	if s.live.touchSession(key) || len(s.credentialRefs(res.conn)) == 0 {
		return
	}
	if idle := s.live.addSession(key); idle != nil {
		go s.sweepLiveStreams(idle)
	}
}

// recheckSweptSessions closes the credentialed plugin sessions whose
// connection may no longer be used. Like a stream, a session survives a few
// failed lookups.
func (s *Server) recheckSweptSessions(ctx context.Context) {
	if s.deps.Sessions == nil {
		return
	}
	lookup := newAccessLookup(s)
	checkCtx, cancel := context.WithTimeout(ctx, s.liveRecheckTimeout())
	defer cancel()
	for _, key := range s.live.sweptSessions(s.deps.Sessions.Keys) {
		denied, err := lookup.sessionVerdict(checkCtx, key)
		if err != nil {
			s.deps.Logger.Warn("plugin session access recheck failed", "connection", key.ConnectionID, "err", err)
		}
		if denied || s.live.sessionLookupFailed(key, err != nil) {
			s.deps.Sessions.Close(key)
			s.live.forgetSession(key)
		}
	}
}

// mayUseConnection is the connection-level part of authorisation: an enabled
// user who owns the connection or holds a grant on it, and whose connection's
// owner may still use the credentials it signs in with. Any store error counts
// as no.
func (a *accessLookup) mayUseConnection(ctx context.Context, key session.Key) bool {
	denied, err := a.sessionVerdict(ctx, key)
	return !denied && err == nil
}

// sessionVerdict tells a denial apart from a store that could not answer.
func (a *accessLookup) sessionVerdict(ctx context.Context, key session.Key) (denied bool, lookup error) {
	user, err := a.user(ctx, key.ActorScope)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if user.Disabled || len(user.Roles) == 0 {
		return true, nil
	}
	conn, err := a.conn(ctx, key.ConnectionID)
	if errors.Is(err, store.ErrNotFound) {
		return true, nil
	} else if err != nil {
		return false, err
	}
	if conn.OwnerID != user.ID {
		g, err := a.grant(ctx, conn.ID, user.ID)
		if err != nil {
			return false, err
		}
		if g == nil {
			return true, nil
		}
	}
	lost, err := a.lostCredential(ctx, conn.OwnerID, a.s.credentialRefs(conn))
	if err != nil {
		return false, err
	}
	return lost != "", nil
}

// The triggers below run after the change is saved and off the request, so a
// change touching many streams does not hold up the response.

func (s *Server) recheckUser(ctx context.Context, userID string) {
	go s.recheckLiveAccess(context.WithoutCancel(ctx), func(u, _ string) bool { return u == userID })
}

func (s *Server) recheckGrantee(ctx context.Context, connectionID, userID string) {
	go s.recheckLiveAccess(context.WithoutCancel(ctx), func(u, c string) bool { return u == userID && c == connectionID })
}

// accessVerdictAtOpen re-authorises a stream that has not registered yet. A
// store that cannot answer gives no verdict: the stream is checked again once
// it opens.
func (s *Server) accessVerdictAtOpen(ctx context.Context, res resolved) error {
	ls := &liveStream{res: res, credentials: s.credentialRefs(res.conn)}
	if sess, ok := sessionFrom(ctx); ok {
		ls.authSession = sess.ID
		ls.sessionVersion = sess.SessionVersion
		ls.sessionExpiry = sess.ExpiresAt
	}
	checkCtx, cancel := context.WithTimeout(ctx, s.liveRecheckTimeout())
	defer cancel()
	denied, err := newAccessLookup(s).verdict(checkCtx, ls)
	if err != nil {
		s.deps.Logger.Warn("access check of an opening stream failed; it reconnects and is checked again", "route", res.route.ID, "err", err)
	}
	return denied
}

// recheckConnection runs in the request: callers close the connection's
// sessions next, and its streams must end with the access verdict first.
func (s *Server) recheckConnection(ctx context.Context, connectionID string) {
	s.recheckLiveAccess(ctx, func(_, c string) bool { return c == connectionID })
}

// restartConnectionStreams ends a connection's open streams after a change to
// how it is reached: they run on clients built from the old settings, which
// may no longer be allowed (a context switching turned off). A stream already
// ended with an access verdict keeps it.
func (s *Server) restartConnectionStreams(connectionID string) {
	for _, ls := range s.live.matching(func(ls *liveStream) bool { return ls.res.conn.ID == connectionID }) {
		ls.ended.Do(ls.restart)
	}
}

// endSignedOutStreams ends the streams a browser session opened once that
// session signs out.
func (s *Server) endSignedOutStreams(ctx context.Context, authSession string) {
	if authSession == "" {
		return
	}
	for _, ls := range s.live.matching(func(ls *liveStream) bool { return ls.authSession == authSession }) {
		s.finish(ctx, ls, errSignedOut)
	}
}

// endCredentialUse runs after a credential stops being shared with a user. A
// connection resolves its credentials through its owner, so the connections
// that user owns and that sign in with it have lost it. Each open stream
// recorded the credentials its connection signed in with, so those streams are
// rechecked (failing closed) without listing connections; the plugin sessions
// to recheck come from the listing, or are all of them when it fails. The same
// check runs right after a stream registers and in the periodic sweep, which
// covers a revoke mid-dial and one made on another instance.
func (s *Server) endCredentialUse(ctx context.Context, credentialID, formerHolder string) {
	ctx = context.WithoutCancel(ctx)
	go func() {
		s.recheckStreams(ctx, s.live.matching(func(ls *liveStream) bool {
			return slices.Contains(ls.credentials, credentialID)
		}), triggeredCheck)
		match := func(string, string) bool { return true }
		if s.deps.Connections != nil {
			conns, err := s.deps.Connections.ReferencingCredential(ctx, credentialID)
			if err != nil {
				s.deps.Logger.Warn("credential revoke: listing connections failed; rechecking every session", "credential", credentialID, "err", err)
			} else {
				affected := map[string]bool{}
				for _, c := range conns {
					if c.OwnerID == formerHolder {
						affected[c.ID] = true
					}
				}
				match = func(_, connectionID string) bool { return affected[connectionID] }
			}
		}
		s.closeLostSessions(ctx, match)
	}()
}
