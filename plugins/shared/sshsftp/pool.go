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

// pooledClient is one SSH connection and the session channels open on it.
type pooledClient struct {
	client *ssh.Client
	open   int
	dead   chan struct{}
}

func newPooledClient(client *ssh.Client) *pooledClient {
	pc := &pooledClient{client: client, dead: make(chan struct{})}
	go func() {
		_ = client.Wait()
		close(pc.dead)
	}()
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
func (s *Session) openChannel(ctx context.Context) (*ssh.Session, func(), error) {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if !s.primary.alive() {
		if err := s.redialPrimary(ctx); err != nil {
			return nil, nil, err
		}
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

	for _, pc := range append([]*pooledClient{s.primary}, s.overflow...) {
		sess, err := pc.client.NewSession()
		if err != nil && pc == s.primary && transportFailed(err) {
			// The transport can fail before Wait reports the drop.
			if rerr := s.redialPrimary(ctx); rerr != nil {
				return nil, nil, rerr
			}
			pc = s.primary
			sess, err = pc.client.NewSession()
		}
		if err == nil {
			pc.open++
			return sess, s.releaser(pc), nil
		}
		if !channelRefused(err) {
			if pc == s.primary {
				return nil, nil, fmt.Errorf("%w: open an SSH session: %v", plugin.ErrUnavailable, err)
			}
			continue
		}
		if s.perConnection == 0 || pc.open < s.perConnection {
			s.perConnection = pc.open
		}
	}
	if s.redial == nil || len(s.overflow) >= maxOverflowClients {
		return nil, nil, s.sessionsExhausted()
	}
	client, err := s.redial(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: open another connection to the server: %v", plugin.ErrUnavailable, err)
	}
	sess, err := client.NewSession()
	if err != nil {
		_ = client.Close()
		if channelRefused(err) {
			return nil, nil, s.sessionsExhausted()
		}
		return nil, nil, fmt.Errorf("%w: open an SSH session: %v", plugin.ErrUnavailable, err)
	}
	extra := newPooledClient(client)
	extra.open = 1
	s.overflow = append(s.overflow, extra)
	return sess, s.releaser(extra), nil
}

// redialPrimary replaces a dropped primary connection. Channels still open on
// the old one end with it. Callers hold s.poolMu.
func (s *Session) redialPrimary(ctx context.Context) error {
	if s.redial == nil {
		return errConnectionLost
	}
	client, err := s.redial(ctx)
	if err != nil {
		return fmt.Errorf("%w: reconnect to the server: %v", plugin.ErrUnavailable, err)
	}
	_ = s.primary.client.Close()
	s.primary = newPooledClient(client)
	return nil
}

var errConnectionLost = fmt.Errorf("%w: the connection to the server was lost", plugin.ErrUnavailable)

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
		})
	}
}

func (s *Session) primaryClient() *ssh.Client {
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	return s.primary.client
}

func (s *Session) closePool() error {
	s.poolMu.Lock()
	primary, overflow := s.primary, s.overflow
	s.overflow = nil
	s.poolMu.Unlock()
	for _, extra := range overflow {
		_ = extra.client.Close()
	}
	return primary.client.Close()
}
