package vnc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// How long an authenticated spare connection waits to become the next desktop
// channel. VNC servers are slow to greet a new client: x11vnc answers in about
// 0.1 s when idle or at the very moment a viewer leaves, but takes 1-1.4 s for
// a client that arrives in the following seconds, which is exactly when a
// reconnect or a Disconnect/Connect lands. So the connect's health check hands
// its connection to the first desktop, and a viewer leaving dials the next one
// at once.
const spareTTL = 5 * time.Second

// warmTimeout bounds the spare dialled when a viewer leaves.
const warmTimeout = 5 * time.Second

// Session holds the per-connection VNC dial parameters. Each desktop channel
// gets its own authenticated upstream socket.
type Session struct {
	net      plugin.NetTransport
	addr     string
	password string
	viewOnly bool

	mu      sync.Mutex
	spare   *authedConn
	checked bool
	viewers int
	warming bool
	closed  bool
	// released stops viewers that leave after a ReleaseIdle from warming a
	// spare; the next authorised OpenChannel clears it.
	released bool
	// gen changes whenever spares are released, so a spare whose dial began
	// before the release is closed instead of kept.
	gen uint64
	// ttl overrides spareTTL in tests.
	ttl time.Duration
}

type authedConn struct {
	conn       net.Conn
	serverInit []byte
	timer      *time.Timer
}

func (s *Session) dial(ctx context.Context) (*authedConn, error) {
	conn, err := s.net.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, fmt.Errorf("%w: dial vnc target: %w", plugin.ErrUnavailable, err)
	}
	serverInit, err := rfb.DialVNC(ctx, conn, s.password)
	if errors.Is(err, plugin.ErrUnauthorized) {
		_ = conn.Close()
		return nil, err
	}
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	}
	return &authedConn{conn: conn, serverInit: serverInit}, nil
}

func (s *Session) HealthCheck(ctx context.Context) error {
	// The session holds no upstream socket of its own, so with nobody viewing
	// there is nothing to check; probing would log a viewer onto the target
	// every interval until the session idles out.
	s.mu.Lock()
	idle := s.checked && s.viewers == 0
	s.mu.Unlock()
	if idle {
		return nil
	}
	c, err := s.dial(ctx)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Only the connect's check precedes a desktop; the background probes
	// close at once rather than holding a viewer on the target.
	if s.checked {
		_ = c.conn.Close()
		return nil
	}
	s.checked = true
	s.keepSpareLocked(c)
	return nil
}

func (s *Session) keepSpareLocked(c *authedConn) {
	ttl := s.ttl
	if ttl <= 0 {
		ttl = spareTTL
	}
	s.spare = c
	c.timer = time.AfterFunc(ttl, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.spare == c {
			s.dropSpareLocked()
		}
	})
}

// warmSpare dials the next desktop's connection while the target still greets
// quickly. It belongs to this session alone (one user, one connection, the
// dial settings the session was opened with), is handed over only by
// OpenChannel inside the audited desktop route, and is gone after spareTTL.
// Failures are dropped: the next desktop dials as usual.
func (s *Session) warmSpare(gen uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), warmTimeout)
	defer cancel()
	c, err := s.dial(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.warming = false
	if err != nil {
		return
	}
	if s.closed || s.spare != nil || s.gen != gen {
		_ = c.conn.Close()
		return
	}
	s.keepSpareLocked(c)
}

func (s *Session) takeSpare() *authedConn {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.spare
	if c != nil {
		c.timer.Stop()
		s.spare = nil
	}
	return c
}

func (s *Session) dropSpareLocked() {
	if s.spare == nil {
		return
	}
	s.spare.timer.Stop()
	_ = s.spare.conn.Close()
	s.spare = nil
}

func (s *Session) OpenChannel(ctx context.Context, req plugin.ChannelRequest) (plugin.Channel, error) {
	if req.Kind != plugin.StreamDesktop {
		return nil, plugin.ErrNotSupported
	}
	c := s.takeSpare()
	if c == nil {
		var err error
		if c, err = s.dial(ctx); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	s.viewers++
	s.released = false
	s.mu.Unlock()
	return &desktopChannel{conn: c.conn, serverInit: c.serverInit, viewOnly: s.viewOnly, done: s.viewerLeft}, nil
}

func (s *Session) viewerLeft() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.viewers--
	if s.closed || s.released || s.spare != nil || s.warming {
		return
	}
	s.warming = true
	go s.warmSpare(s.gen)
}

// ReleaseIdle closes the spare connection and cancels one being dialled. The
// core calls it when the session's user signs out or may have lost access.
func (s *Session) ReleaseIdle() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gen++
	s.released = true
	s.dropSpareLocked()
}

func (s *Session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.gen++
	s.dropSpareLocked()
	return nil
}

// desktopChannel carries the authenticated upstream RFB byte stream.
type desktopChannel struct {
	conn       io.ReadWriteCloser
	serverInit []byte
	viewOnly   bool
	done       func()
	closeOnce  sync.Once
}

func (c *desktopChannel) Kind() plugin.StreamKind     { return plugin.StreamDesktop }
func (c *desktopChannel) Read(p []byte) (int, error)  { return c.conn.Read(p) }
func (c *desktopChannel) Write(p []byte) (int, error) { return c.conn.Write(p) }
func (c *desktopChannel) Close() error {
	if c.done != nil {
		c.closeOnce.Do(c.done)
	}
	return c.conn.Close()
}
func (c *desktopChannel) ServerInit() []byte { return c.serverInit }
func (c *desktopChannel) ViewOnly() bool     { return c.viewOnly }

// desktopStream bridges the browser's noVNC client to the authenticated
// upstream RFB session.
func desktopStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	si, ok := ch.(interface{ ServerInit() []byte })
	if !ok {
		return fmt.Errorf("%w: desktop channel missing server init", plugin.ErrUnavailable)
	}
	vo, _ := ch.(interface{ ViewOnly() bool })
	return rfb.BridgeDesktop(client.Context(), client, ch, si.ServerInit(), vo != nil && vo.ViewOnly())
}

var _ plugin.IdleReleaser = (*Session)(nil)
