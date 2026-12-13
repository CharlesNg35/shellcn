package sshsftp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func connectWith(t *testing.T, srv *sshTestServer, dialer plugin.NetTransport) *Session {
	t.Helper()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: dialer})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*Session)
}

func TestRedialPanicFailsEveryWaiterInsteadOfCrashing(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	s := connectWith(t, srv, pluginNet{})
	entered := make(chan struct{})
	release := make(chan struct{})
	s.redial = func(context.Context) (*ssh.Client, error) {
		close(entered)
		<-release
		panic("dialer bug")
	}
	srv.dropConnections()
	waitDead(t, s)

	errs := make(chan error, 3)
	for range 3 {
		go func() {
			_, err := s.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
			errs <- err
		}()
	}
	<-entered
	time.Sleep(50 * time.Millisecond)
	close(release)
	for range 3 {
		err := <-errs
		if !errors.Is(err, plugin.ErrUnavailable) || !strings.Contains(err.Error(), "dialer bug") {
			t.Fatalf("open after a panicking redial = %v, want an unavailable error naming the panic", err)
		}
	}
	s.poolMu.Lock()
	defer s.poolMu.Unlock()
	if s.primaryDial != nil {
		t.Fatal("the panicked redial was left in flight")
	}
}

func TestCloseAbortsABlockedDial(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	g := newGatedNet()
	s := connectWith(t, srv, g)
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
	start := time.Now()
	closed := make(chan struct{})
	go func() {
		_ = s.Close()
		close(closed)
	}()
	deadline := time.After(time.Second)
	for range 3 {
		select {
		case err := <-errs:
			if !errors.Is(err, errConnectionLost) {
				t.Fatalf("open after Close = %v, want connection lost", err)
			}
		case <-deadline:
			t.Fatal("Close left an open blocked on its dial")
		}
	}
	select {
	case <-closed:
	case <-deadline:
		t.Fatal("Close did not return while a dial was blocked")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("Close and the pending opens took %v", took)
	}
}

func TestSpareExtraServesWhileThePrimaryIsDead(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()
	g := newGatedNet()
	s := connectWith(t, srv, g)
	openTerminals(t, s, 3)
	s.poolMu.Lock()
	dead := s.primary
	extras := len(s.overflow)
	s.poolMu.Unlock()
	if extras != 1 {
		t.Fatalf("extra connections = %d, want 1", extras)
	}
	_ = dead.client.Close()
	waitDead(t, s)

	g.armed.Store(true)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ch, err := s.OpenChannel(ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal})
	if err != nil {
		t.Fatalf("open with a spare extra and a dead primary = %v, want it served without a dial", err)
	}
	_ = ch.Close()
	select {
	case <-g.entered:
		t.Fatal("dialed although an extra connection had room")
	default:
	}
}
