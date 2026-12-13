package vnc

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type fakeNetTransport struct {
	dial func(context.Context, string, string) (net.Conn, error)
}

func (f fakeNetTransport) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return f.dial(ctx, network, addr)
}

func (fakeNetTransport) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func TestHealthCheckHandsItsConnectionToTheNextChannel(t *testing.T) {
	srv, cli := net.Pipe()
	closed := make(chan struct{})
	go serveVNCNoAuth(t, srv, closed)

	var dials atomic.Int32
	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			if dials.Add(1) > 1 {
				return nil, errors.New("target gone")
			}
			return cli, nil
		}},
		addr: "127.0.0.1:5900",
	}
	defer func() { _ = s.Close() }()
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("health check: %v", err)
	}
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatalf("open channel: %v", err)
	}
	if n := dials.Load(); n != 1 {
		t.Fatalf("dials = %d, want the health check's connection reused", n)
	}
	init := ch.(interface{ ServerInit() []byte }).ServerInit()
	if binary.BigEndian.Uint16(init[0:]) != 800 {
		t.Fatalf("server init = %v", init)
	}
	_ = ch.Close()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("closing the channel should close the upstream connection")
	}
}

func TestSessionCloseDropsAnUnusedHealthCheckConnection(t *testing.T) {
	srv, cli := net.Pipe()
	closed := make(chan struct{})
	go serveVNCNoAuth(t, srv, closed)

	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			return cli, nil
		}},
		addr: "127.0.0.1:5900",
	}
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("health check: %v", err)
	}
	_ = s.Close()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("session close should close the unused probe connection")
	}
	if c := s.takeSpare(); c != nil {
		t.Fatal("a closed session must not hand out a connection")
	}
}

func serveVNCNoAuth(t *testing.T, conn net.Conn, closed chan<- struct{}) {
	t.Helper()
	defer close(closed)
	defer func() { _ = conn.Close() }()
	if _, err := conn.Write([]byte("RFB 003.008\n")); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, make([]byte, 12)); err != nil {
		return
	}
	if _, err := conn.Write([]byte{1, 1}); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, make([]byte, 1)); err != nil {
		return
	}
	if _, err := conn.Write([]byte{0, 0, 0, 0}); err != nil {
		return
	}
	if _, err := io.ReadFull(conn, make([]byte, 1)); err != nil {
		return
	}
	init := make([]byte, 24)
	binary.BigEndian.PutUint16(init[0:], 800)
	binary.BigEndian.PutUint16(init[2:], 600)
	_, _ = conn.Write(init)
	_, _ = io.Copy(io.Discard, conn)
}

var _ plugin.NetTransport = fakeNetTransport{}

func TestParseConnectOptionsRejectsURLHostAndUnknownAuth(t *testing.T) {
	base := map[string]any{"host": "https://vnc.example", "password": "p"}
	if _, err := parseConnectOptions(plugin.ConnectConfig{Config: base}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("URL host should fail as invalid input, got %v", err)
	}
	base["host"] = "vnc.example"
	base["auth"] = "token"
	if _, err := parseConnectOptions(plugin.ConnectConfig{Config: base}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown auth should fail as invalid input, got %v", err)
	}
}

func TestParseConnectOptionsRequiresPasswordUnlessAuthNone(t *testing.T) {
	if _, err := parseConnectOptions(plugin.ConnectConfig{Config: map[string]any{"host": "vnc.example"}}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("missing password should fail as invalid input, got %v", err)
	}
	opts, err := parseConnectOptions(plugin.ConnectConfig{Config: map[string]any{"host": "vnc.example", "auth": "none"}})
	if err != nil {
		t.Fatalf("auth none should not require password: %v", err)
	}
	if opts.Password != "" {
		t.Fatalf("auth none password = %q, want empty", opts.Password)
	}
}

func TestManifestEnablesVNCResizeAndClipboard(t *testing.T) {
	tab := New().Manifest().Tabs[0]
	cfg, ok := tab.Config.(plugin.RemoteDesktopConfig)
	if !ok {
		t.Fatalf("remote desktop config = %T", tab.Config)
	}
	if !cfg.Resize {
		t.Fatalf("vnc remote desktop config = %#v, want resize enabled", cfg)
	}
	if !cfg.Clipboard {
		t.Fatalf("vnc remote desktop config = %#v, want clipboard enabled", cfg)
	}
}

func TestOnlyTheConnectHealthCheckKeepsItsConnection(t *testing.T) {
	var mu sync.Mutex
	var closed []chan struct{}
	conn := func(i int) chan struct{} { mu.Lock(); defer mu.Unlock(); return closed[i] }
	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			srv, cli := net.Pipe()
			done := make(chan struct{})
			mu.Lock()
			closed = append(closed, done)
			mu.Unlock()
			go serveVNCNoAuth(t, srv, done)
			return cli, nil
		}},
		addr: "127.0.0.1:5900",
	}
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("connect check: %v", err)
	}
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("background check: %v", err)
	}
	select {
	case <-conn(1):
	case <-time.After(10 * time.Second):
		t.Fatal("a background health check must close its connection")
	}
	select {
	case <-conn(0):
		t.Fatal("the connect's connection is the open desktop and must stay up")
	default:
	}
	_ = ch.Close()
	_ = s.Close()
}

func TestWrongPasswordIsUnauthorizedNotUnavailable(t *testing.T) {
	srv, cli := net.Pipe()
	go func() {
		defer func() { _ = srv.Close() }()
		_, _ = srv.Write([]byte("RFB 003.008\n"))
		_, _ = io.ReadFull(srv, make([]byte, 12))
		_, _ = srv.Write([]byte{1, 2})
		_, _ = io.ReadFull(srv, make([]byte, 1))
		_, _ = srv.Write(make([]byte, 16))
		_, _ = io.ReadFull(srv, make([]byte, 16))
		reason := "password check failed!"
		msg := []byte{0, 0, 0, 1, 0, 0, 0, byte(len(reason))}
		_, _ = srv.Write(append(msg, reason...))
	}()
	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			return cli, nil
		}},
		addr:     "127.0.0.1:5900",
		password: "wrong",
	}
	err := s.HealthCheck(context.Background())
	if !errors.Is(err, plugin.ErrUnauthorized) || errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("err = %v, want unauthorized only", err)
	}
}

func TestHealthCheckSkipsASessionNobodyIsViewing(t *testing.T) {
	var dials atomic.Int32
	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			srv, cli := net.Pipe()
			go serveVNCNoAuth(t, srv, make(chan struct{}))
			return cli, nil
		}},
		addr: "127.0.0.1:5900",
	}
	defer func() { _ = s.Close() }()
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatal(err)
	}
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.HealthCheck(context.Background()); err != nil || dials.Load() != 2 {
		t.Fatalf("with a viewer the check must probe the target: dials=%d err=%v", dials.Load(), err)
	}
	_ = ch.Close()
	_ = ch.Close()
	waitFor(t, func() bool { return s.hasSpare() })
	if err := s.HealthCheck(context.Background()); err != nil || dials.Load() != 3 {
		t.Fatalf("without a viewer the check must not dial (only the warm spare did): dials=%d err=%v", dials.Load(), err)
	}
}

func (s *Session) hasSpare() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.spare != nil
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func pipeTarget(t *testing.T, dials *atomic.Int32) fakeNetTransport {
	return fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
		dials.Add(1)
		srv, cli := net.Pipe()
		go serveVNCNoAuth(t, srv, make(chan struct{}))
		return cli, nil
	}}
}

func TestALeavingViewerWarmsTheNextDesktopsConnection(t *testing.T) {
	var dials atomic.Int32
	s := &Session{net: pipeTarget(t, &dials), addr: "127.0.0.1:5900"}
	defer func() { _ = s.Close() }()
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	waitFor(t, s.hasSpare)
	if n := dials.Load(); n != 2 {
		t.Fatalf("dials = %d, want the desktop and one warm spare", n)
	}
	again, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = again.Close() }()
	if n := dials.Load(); n != 2 {
		t.Fatalf("dials = %d, the reconnect should take the warm spare", n)
	}
}

func TestAWarmSpareIsNotKeptForAClosedSession(t *testing.T) {
	var dials atomic.Int32
	gate := make(chan struct{})
	inner := pipeTarget(t, &dials)
	s := &Session{
		net: fakeNetTransport{dial: func(ctx context.Context, n, a string) (net.Conn, error) {
			if dials.Load() == 1 {
				<-gate
			}
			return inner.DialContext(ctx, n, a)
		}},
		addr: "127.0.0.1:5900",
	}
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	_ = s.Close()
	close(gate)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.warming })
	if s.hasSpare() {
		t.Fatal("a session closed while the spare was dialling must not keep it")
	}
}

func TestAFailedWarmUpLeavesTheNextDesktopToDial(t *testing.T) {
	var dials atomic.Int32
	inner := pipeTarget(t, &dials)
	s := &Session{
		net: fakeNetTransport{dial: func(ctx context.Context, n, a string) (net.Conn, error) {
			if dials.Load() == 1 {
				dials.Add(1)
				return nil, errors.New("target restarting")
			}
			return inner.DialContext(ctx, n, a)
		}},
		addr: "127.0.0.1:5900",
	}
	defer func() { _ = s.Close() }()
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.warming && dials.Load() == 2 })
	next, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatalf("the next desktop must dial on its own: %v", err)
	}
	_ = next.Close()
}

func warmedSession(t *testing.T, dials *atomic.Int32) *Session {
	t.Helper()
	s := &Session{net: pipeTarget(t, dials), addr: "127.0.0.1:5900"}
	t.Cleanup(func() { _ = s.Close() })
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	waitFor(t, s.hasSpare)
	return s
}

func TestReleasingIdleConnectionsDropsTheWarmSpare(t *testing.T) {
	var dials atomic.Int32
	s := warmedSession(t, &dials)
	s.ReleaseIdle()
	if s.hasSpare() {
		t.Fatal("a released session kept its spare")
	}
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ch.Close() }()
	if n := dials.Load(); n != 3 {
		t.Fatalf("dials = %d, the next desktop after a release must dial afresh", n)
	}
}

func TestAViewerLeavingAfterAReleaseDoesNotWarmAgain(t *testing.T) {
	var dials atomic.Int32
	s := &Session{net: pipeTarget(t, &dials), addr: "127.0.0.1:5900"}
	defer func() { _ = s.Close() }()
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	s.ReleaseIdle()
	_ = ch.Close()
	time.Sleep(50 * time.Millisecond)
	if s.hasSpare() || dials.Load() != 1 {
		t.Fatalf("a viewer leaving after sign-out warmed a spare (dials %d)", dials.Load())
	}
}

func TestAReleaseDuringWarmUpDiscardsTheDial(t *testing.T) {
	var dials atomic.Int32
	gate := make(chan struct{})
	inner := pipeTarget(t, &dials)
	s := &Session{
		net: fakeNetTransport{dial: func(ctx context.Context, n, a string) (net.Conn, error) {
			if dials.Load() == 1 {
				<-gate
			}
			return inner.DialContext(ctx, n, a)
		}},
		addr: "127.0.0.1:5900",
	}
	defer func() { _ = s.Close() }()
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	s.ReleaseIdle()
	close(gate)
	waitFor(t, func() bool { s.mu.Lock(); defer s.mu.Unlock(); return !s.warming })
	if s.hasSpare() {
		t.Fatal("a spare dialled before the release was kept")
	}
}

func TestAnUnusedSpareIsClosedAfterItsTTL(t *testing.T) {
	var dials atomic.Int32
	closed := make(chan struct{})
	s := &Session{
		net: fakeNetTransport{dial: func(context.Context, string, string) (net.Conn, error) {
			dials.Add(1)
			srv, cli := net.Pipe()
			done := make(chan struct{})
			if dials.Load() == 2 {
				done = closed
			}
			go serveVNCNoAuth(t, srv, done)
			return cli, nil
		}},
		addr: "127.0.0.1:5900",
		ttl:  50 * time.Millisecond,
	}
	defer func() { _ = s.Close() }()
	ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	_ = ch.Close()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("the spare's upstream connection was not closed after its TTL")
	}
	waitFor(t, func() bool { return !s.hasSpare() })
	next, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = next.Close() }()
	if n := dials.Load(); n != 3 {
		t.Fatalf("dials = %d, an expired spare must not be reused", n)
	}
}

func TestASessionKeepsAtMostOneSpare(t *testing.T) {
	var dials atomic.Int32
	s := &Session{net: pipeTarget(t, &dials), addr: "127.0.0.1:5900"}
	defer func() { _ = s.Close() }()
	var chans []plugin.Channel
	for range 4 {
		ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamDesktop})
		if err != nil {
			t.Fatal(err)
		}
		chans = append(chans, ch)
	}
	for _, ch := range chans {
		_ = ch.Close()
	}
	waitFor(t, s.hasSpare)
	time.Sleep(50 * time.Millisecond)
	if n := dials.Load(); n != 5 {
		t.Fatalf("dials = %d, want four desktops and a single spare", n)
	}
}
