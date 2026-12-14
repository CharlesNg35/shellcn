package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxOverflowClients bounds the extra SSH connections opened when the server
// refuses more sessions on one connection (OpenSSH's MaxSessions defaults to 10).
const maxOverflowClients = 4

// pooledClient is one SSH connection. open counts its channels plus the
// reservations of opens in flight; live counts only the channels.
type pooledClient struct {
	client *ssh.Client
	open   int
	live   int
	dead   chan struct{}
}

func newPooledClient(client *ssh.Client) *pooledClient {
	pc := &pooledClient{client: client, dead: make(chan struct{})}
	plugin.Go("ssh client wait", func() {
		defer close(pc.dead)
		_ = client.Wait()
	})
	return pc
}

func (pc *pooledClient) alive() bool {
	select {
	case <-pc.dead:
		return false
	default:
		return true
	}
}

func channelRefused(err error) bool {
	var refused *ssh.OpenChannelError
	if !errors.As(err, &refused) {
		return false
	}
	// OpenSSH refuses a session past MaxSessions as ConnectionFailed.
	switch refused.Reason {
	case ssh.ConnectionFailed, ssh.Prohibited, ssh.ResourceShortage:
		return true
	}
	return false
}

// transportFailed reports an error from the connection itself rather than the
// server's answer to the channel request.
func transportFailed(err error) bool {
	var answered *ssh.OpenChannelError
	return !errors.As(err, &answered)
}

// openChannel opens an SSH session channel for a terminal or SFTP. The primary
// connection serves first; when the server refuses another session there, the
// channel goes to an extra connection, closed again with its last channel. A
// primary whose transport died is redialed, so reconnecting after a drop works
// on the first try. release must be called once the channel is closed.
//
// poolMu guards only the bookkeeping: dials and channel opens run unlocked, so
// one slow open never holds up the others. A slot is reserved on a connection
// before opening on it, so its last channel closing meanwhile cannot close it.
func (s *Session) openChannel(ctx context.Context) (*ssh.Session, func(), error) {
	redials := 0
	refused := false
	for attempt := 0; attempt <= maxOverflowClients+2; attempt++ {
		primary, primaryUp, candidates, err := s.candidates()
		if err != nil {
			return nil, nil, err
		}
		redialed := false
		for i, pc := range candidates {
			sess, err := pc.client.NewSession()
			if err == nil {
				s.unreserveAll(candidates[i+1:])
				s.markLive(pc)
				return sess, s.releaser(pc), nil
			}
			s.unreserve(pc)
			if channelRefused(err) {
				refused = true
				s.noteRefusal(pc)
				continue
			}
			if pc != primary {
				continue
			}
			s.unreserveAll(candidates[i+1:])
			// The transport can fail before Wait reports the drop.
			if redials > 0 || !transportFailed(err) {
				return nil, nil, fmt.Errorf("%w: open an SSH session: %w", plugin.ErrUnavailable, err)
			}
			redials++
			if rerr := s.replacePrimary(ctx, primary); rerr != nil {
				return nil, nil, rerr
			}
			redialed = true
			break
		}
		if redialed {
			continue
		}
		// Spare extra connections serve first; a dead primary is redialed
		// only when none of them has room.
		if !primaryUp {
			if redials++; redials > 2 {
				return nil, nil, errConnectionLost
			}
			if err := s.replacePrimary(ctx, primary); err != nil {
				return nil, nil, err
			}
			continue
		}
		sess, release, err := s.openOnExtraConnection(ctx, len(candidates)-1)
		if !errors.Is(err, errRetryOpen) {
			return sess, release, err
		}
	}
	if !refused {
		return nil, nil, errPoolBusy
	}
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	return nil, nil, s.sessionsExhausted()
}

// errPoolBusy ends an open whose connections kept changing under it, without
// the server ever refusing a session.
var errPoolBusy = fmt.Errorf("%w: the SSH connections kept changing while opening a session; try again", plugin.ErrUnavailable)

// errRetryOpen means the connections changed while an open was trying them,
// so one may have room now: look again.
var errRetryOpen = errors.New("retry open")

// candidates reserves a slot on every live connection, primary first, and
// drops extra connections that have died. primaryUp is false when the primary
// has died, which leaves it out of the candidates.
func (s *Session) candidates() (primary *pooledClient, primaryUp bool, all []*pooledClient, err error) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if s.closing() {
		return nil, false, nil, errConnectionLost
	}
	live := s.overflow[:0]
	for _, extra := range s.overflow {
		if extra.alive() {
			live = append(live, extra)
		} else {
			_ = extra.client.Close()
		}
	}
	s.overflow = live
	primaryUp = s.primary.alive()
	if primaryUp {
		all = append(all, s.primary)
	}
	all = append(all, s.overflow...)
	for _, pc := range all {
		pc.open++
	}
	return s.primary, primaryUp, all, nil
}

// closing reports a session that Close has begun ending. Callers hold s.poolMu.
func (s *Session) closing() bool {
	return s.closed || s.ctx.Err() != nil
}

func (s *Session) unreserveAll(pcs []*pooledClient) {
	for _, pc := range pcs {
		s.unreserve(pc)
	}
}

func (s *Session) noteRefusal(pc *pooledClient) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if pc.live > 0 && (s.perConnection == 0 || pc.live < s.perConnection) {
		s.perConnection = pc.live
	}
}

func (s *Session) markLive(pc *pooledClient) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	pc.live++
}

// openOnExtraConnection dials another connection for a channel the ones in
// tried (the number of extra connections the caller saw) all refused.
func (s *Session) openOnExtraConnection(ctx context.Context, tried int) (sess *ssh.Session, release func(), err error) {
	s.poolMu.Lock()
	if len(s.overflow) != tried {
		s.poolMu.Unlock()
		return nil, nil, errRetryOpen
	}
	if s.redial == nil || len(s.overflow)+s.dialing >= maxOverflowClients {
		dialed := s.dialed
		inFlight := s.dialing > 0
		exhausted := s.sessionsExhausted()
		s.poolMu.Unlock()
		if !inFlight {
			return nil, nil, exhausted
		}
		select {
		case <-dialed:
			return nil, nil, errRetryOpen
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		}
	}
	s.dialing++
	if s.dialed == nil {
		s.dialed = make(chan struct{})
	}
	s.poolMu.Unlock()

	var client *ssh.Client
	defer func() {
		s.poolMu.Lock()
		defer s.poolMu.Unlock()
		s.dialing--
		close(s.dialed)
		s.dialed = nil
		if s.dialing > 0 {
			s.dialed = make(chan struct{})
		}
		if sess == nil {
			if err != nil && s.closing() {
				err = errConnectionLost
			}
			return
		}
		if s.closing() {
			_ = sess.Close()
			_ = client.Close()
			sess, release, err = nil, nil, errConnectionLost
			return
		}
		extra := newPooledClient(client)
		s.watch(extra)
		extra.open, extra.live = 1, 1
		s.overflow = append(s.overflow, extra)
		release = s.releaser(extra)
	}()

	dialCtx, stop := s.boundToSession(ctx)
	defer stop()
	client, err = s.redial(dialCtx)
	if err != nil {
		return nil, nil, redialFailed("open another connection to the server", err)
	}
	if sess, err = client.NewSession(); err != nil {
		_ = client.Close()
		if channelRefused(err) {
			s.poolMu.Lock()
			defer s.poolMu.Unlock()
			return nil, nil, s.sessionsExhausted()
		}
		return nil, nil, fmt.Errorf("%w: open an SSH session: %w", plugin.ErrUnavailable, err)
	}
	return sess, nil, nil
}

// boundToSession ends ctx when the session closes too, so Close aborts dials.
func (s *Session) boundToSession(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(s.ctx, plugin.Guard("ssh session cancel", cancel))
	return ctx, func() {
		stop()
		cancel()
	}
}

// redialFailed keeps a changed host key typed, so it reaches the person as
// the host-key trust flow rather than a generic reconnect error.
func redialFailed(what string, err error) error {
	var mismatch *hostKeyChangedError
	if errors.As(err, &mismatch) {
		return mismatch
	}
	return fmt.Errorf("%w: %s: %v", plugin.ErrUnavailable, what, err) //nolint:errorlint // redialFailed: a failed redial is unavailable whatever the dial failed with
}

// replacePrimary redials a dropped primary connection once, however many
// opens find it dead at the same time. The dial belongs to the session, not to
// the open that started it, so one caller giving up never fails the others;
// each caller still stops waiting when its own ctx ends. Channels still open
// on the old connection end with it.
func (s *Session) replacePrimary(ctx context.Context, dead *pooledClient) error {
	s.poolMu.Lock()
	if s.primary != dead {
		s.poolMu.Unlock()
		return nil
	}
	d := s.primaryDial
	if d == nil {
		if s.redial == nil || s.closing() {
			s.poolMu.Unlock()
			return errConnectionLost
		}
		d = &dialCall{done: make(chan struct{})}
		s.primaryDial = d
		plugin.Go("ssh redial", func() { s.dialPrimary(d, dead) })
	}
	s.poolMu.Unlock()
	select {
	case <-d.done:
		return d.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Session) dialPrimary(d *dialCall, dead *pooledClient) {
	var client *ssh.Client
	var err error
	panicked := false
	defer func() {
		// The dial runs on a goroutine the session owns, where no request
		// handler can recover: a panic becomes every waiter's error instead.
		if r := recover(); r != nil {
			plugin.LogPanic(nil, "ssh redial", r)
			client, panicked = nil, true
		}
		s.poolMu.Lock()
		s.primaryDial = nil
		switch {
		case panicked:
			d.err = errRedialPanicked
		case s.closing():
			if client != nil {
				_ = client.Close()
			}
			d.err = errConnectionLost
		case err != nil:
			d.err = redialFailed("reconnect to the server", err)
		case client == nil:
			d.err = errConnectionLost
		default:
			_ = dead.client.Close()
			s.primary = newPooledClient(client)
			s.watch(s.primary)
		}
		s.poolMu.Unlock()
		close(d.done)
	}()
	client, err = s.redial(s.ctx)
}

type dialCall struct {
	done chan struct{}
	err  error
}

// errRedialPanicked keeps the panic's value and stack in the log only.
var errRedialPanicked = fmt.Errorf("%w: reconnecting to the server failed unexpectedly; try again", plugin.ErrUnavailable)

var errConnectionLost = fmt.Errorf("%w: the connection to the server was lost", plugin.ErrUnavailable)

// sessionsExhausted explains a refused session. Callers hold s.poolMu.
func (s *Session) sessionsExhausted() error {
	connections := 1 + len(s.overflow)
	if s.redial != nil {
		connections = 1 + maxOverflowClients
	}
	if s.perConnection > 0 {
		sessions := "sessions"
		if s.perConnection == 1 {
			sessions = "session"
		}
		return fmt.Errorf("%w: the server allows only %d SSH %s per connection, and all %d connections are in use. Close a terminal, or raise MaxSessions in the server's sshd_config",
			plugin.ErrUnavailable, s.perConnection, sessions, connections)
	}
	return fmt.Errorf("%w: the server refused another SSH session. Close a terminal, or raise MaxSessions in the server's sshd_config", plugin.ErrUnavailable)
}

func (s *Session) releaser(pc *pooledClient) func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			s.poolMu.Lock()
			defer s.poolMu.Unlock()
			pc.live--
			s.unreserveLocked(pc)
		})
	}
}

// unreserve gives back one slot on pc and closes an extra connection left
// with none.
func (s *Session) unreserve(pc *pooledClient) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	s.unreserveLocked(pc)
}

func (s *Session) unreserveLocked(pc *pooledClient) {
	pc.open--
	if pc == s.primary || pc.open > 0 {
		return
	}
	for i, extra := range s.overflow {
		if extra == pc {
			s.overflow = append(s.overflow[:i], s.overflow[i+1:]...)
			break
		}
	}
	_ = pc.client.Close()
}

// liveConnections lists the primary and the extra connections still up,
// primary first, with the primary itself so a dead one can be redialed.
func (s *Session) liveConnections() (*pooledClient, []*pooledClient) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	var live []*pooledClient
	if s.primary.alive() {
		live = append(live, s.primary)
	}
	for _, extra := range s.overflow {
		if extra.alive() {
			live = append(live, extra)
		}
	}
	return s.primary, live
}

func (s *Session) closePool() error {
	s.poolMu.Lock()
	s.closed = true
	primary, overflow := s.primary, s.overflow
	s.overflow = nil
	s.poolMu.Unlock()
	for _, extra := range overflow {
		_ = extra.client.Close()
	}
	return primary.client.Close()
}
