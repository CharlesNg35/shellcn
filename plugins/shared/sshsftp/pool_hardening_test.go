package sshsftp

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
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

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestRedialPanicFailsEveryWaiterInsteadOfCrashing(t *testing.T) {
	logs := &syncBuffer{}
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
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
		if !errors.Is(err, errRedialPanicked) {
			t.Fatalf("open after a panicking redial = %v, want the fixed unexpected-failure error", err)
		}
		if msg := plugin.UserMessage(err); msg != "reconnecting to the server failed unexpectedly; try again" {
			t.Fatalf("user message = %q", msg)
		}
	}
	logged := logs.String()
	if !strings.Contains(logged, `where="ssh redial"`) || !strings.Contains(logged, "dialPrimary") {
		t.Fatalf("the panic was not logged with its place and stack:\n%s", logged)
	}
	if strings.Contains(logged, "dialer bug") {
		t.Fatalf("a panic value that is not a runtime error must be logged by its type only:\n%s", logged)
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

func TestHealthCheckPassesOnExtrasAndRedialsADeadPrimary(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()
	s := connectWith(t, srv, pluginNet{})
	terminals := openTerminals(t, s, 3)
	s.poolMu.Lock()
	dead := s.primary
	s.poolMu.Unlock()
	_ = dead.client.Close()
	waitDead(t, s)

	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("health check with a live extra connection = %v, want healthy", err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.poolMu.Lock()
		replaced := s.primary != dead && s.primary.alive()
		s.poolMu.Unlock()
		if replaced {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the dead primary was not redialed in the background")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := terminals[2].Write([]byte("x")); err != nil {
		t.Fatalf("terminal on the extra connection after the health check: %v", err)
	}
	if err := s.HealthCheck(context.Background()); err != nil {
		t.Fatalf("health check after the redial = %v", err)
	}
}

func TestHealthCheckFailsWhenNothingAnswers(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	s := connectWith(t, srv, pluginNet{})
	srv.dropConnections()
	waitDead(t, s)
	if err := s.HealthCheck(context.Background()); err == nil {
		t.Fatal("health check with every connection down passed")
	}
}
