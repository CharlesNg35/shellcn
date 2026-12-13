package sshsftp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// gatedNet blocks dials while armed, until released or the dial ctx ends.
type gatedNet struct {
	armed   atomic.Bool
	entered chan struct{}
	release chan struct{}
}

func newGatedNet() *gatedNet {
	return &gatedNet{entered: make(chan struct{}, 64), release: make(chan struct{})}
}

func (g *gatedNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if g.armed.Load() {
		g.entered <- struct{}{}
		select {
		case <-g.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (*gatedNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func waitDead(t *testing.T, s *Session) {
	t.Helper()
	s.poolMu.Lock()
	pc := s.primary
	s.poolMu.Unlock()
	select {
	case <-pc.dead:
	case <-time.After(5 * time.Second):
		t.Fatal("primary not seen as dead")
	}
}

func TestReviewRedialRejectsChangedHostKey(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	signer, _ := ssh.NewSignerFromKey(key)
	srv.serverConfig.AddHostKey(signer) // replaces the RSA key
	srv.dropConnections()
	waitDead(t, s)
	_, err = s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
	if err == nil || !strings.Contains(err.Error(), "host key changed") {
		t.Fatalf("open after key change = %v, want host key changed", err)
	}
	var untrusted *plugin.UntrustedError
	if !errors.As(err, &untrusted) || !untrusted.Challenge.Mismatch {
		t.Fatalf("open after key change = %T, want the typed host-key mismatch", err)
	}
	if _, err := s.Filesystem(); !errors.As(err, &untrusted) {
		t.Fatalf("file browser after key change = %v, want the typed host-key mismatch", err)
	}
}

func TestReviewLeaderCancelDoesNotFailWaiters(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	g := newGatedNet()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: g})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	srv.dropConnections()
	waitDead(t, s)
	g.armed.Store(true)

	leaderCtx, cancel := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	go func() {
		ch, err := s.OpenChannel(leaderCtx, plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		if ch != nil {
			_ = ch.Close()
		}
		leaderErr <- err
	}()
	<-g.entered
	waiterErr := make(chan error, 1)
	go func() {
		ch, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		if ch != nil {
			_ = ch.Close()
		}
		waiterErr <- err
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	if err := <-leaderErr; err == nil {
		t.Fatal("the cancelled leader opened a channel")
	}
	g.armed.Store(false)
	close(g.release)
	if err := <-waiterErr; err != nil {
		t.Fatalf("waiter with a live ctx failed because the leader cancelled: %v", err)
	}
}

func TestReviewCancelMidExtraDialKeepsTheCap(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 1
	defer srv.Close()
	g := newGatedNet()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: g})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	openTerminals(t, s, 1)

	g.armed.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.OpenChannel(ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		done <- err
	}()
	<-g.entered
	cancel()
	if err := <-done; err == nil {
		t.Fatal("cancelled open succeeded")
	}
	g.armed.Store(false)
	s.poolMu.Lock()
	dialing, dialed, open := s.dialing, s.dialed, s.primary.open
	s.poolMu.Unlock()
	if dialing != 0 || dialed != nil || open != 1 {
		t.Fatalf("after cancel: dialing=%d dialed=%v primary.open=%d", dialing, dialed, open)
	}
	openTerminals(t, s, maxOverflowClients)
}

func TestReviewReservationsBalanceUnderChurn(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	s := sess.(*Session)
	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), time.Duration(i%4)*time.Millisecond+time.Microsecond)
			defer cancel()
			if i%3 == 0 {
				ctx = context.Background()
			}
			ch, err := s.OpenChannel(ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal})
			if err == nil {
				time.Sleep(time.Duration(i%5) * time.Millisecond)
				_ = ch.Close()
			}
		}()
	}
	wg.Wait()
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if s.primary.open != 0 || s.primary.live != 0 || len(s.overflow) != 0 || s.dialing != 0 || s.dialed != nil {
		t.Fatalf("leak: primary open=%d live=%d overflow=%d dialing=%d", s.primary.open, s.primary.live, len(s.overflow), s.dialing)
	}
}

func TestReviewCloseWithDialInFlightLeaksNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	srv := newSSHServer(t)
	defer srv.Close()
	g := newGatedNet()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: g})
	if err != nil {
		t.Fatal(err)
	}
	s := sess.(*Session)
	srv.dropConnections()
	waitDead(t, s)
	g.armed.Store(true)
	errs := make(chan error, 3)
	for range 3 {
		go func() {
			_, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
			errs <- err
		}()
	}
	<-g.entered
	time.Sleep(50 * time.Millisecond)
	_ = s.Close()
	g.armed.Store(false)
	close(g.release)
	for range 3 {
		if err := <-errs; !errors.Is(err, errConnectionLost) {
			t.Fatalf("open after close = %v, want connection lost", err)
		}
	}
	srv.Close()
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before {
		buf := make([]byte, 1<<16)
		t.Fatalf("goroutines %d > %d\n%s", n, before, buf[:runtime.Stack(buf, true)])
	}
}
