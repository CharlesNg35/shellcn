package sshsftp

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestOpenTerminalAndSFTPLazilyShareClient(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	cfg := srv.config()

	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		ch, err := sshSess.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		if err != nil {
			errs <- err
			return
		}
		defer func() { _ = ch.Close() }()
		buf := make([]byte, 16)
		if _, err := ch.Read(buf); err != nil {
			errs <- err
		}
	}()
	go func() {
		defer wg.Done()
		fs, err := sshSess.Filesystem()
		if err != nil {
			errs <- err
			return
		}
		if _, err := fs.ReadDir("/"); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent terminal+sftp: %v", err)
		}
	}
}

func TestFilesystemIsLazyAndReused(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	cfg := srv.config()

	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	if sshSess.sftp != nil {
		t.Fatal("sftp opened before first filesystem use")
	}
	first, err := sshSess.Filesystem()
	if err != nil {
		t.Fatalf("Filesystem first: %v", err)
	}
	second, err := sshSess.Filesystem()
	if err != nil {
		t.Fatalf("Filesystem second: %v", err)
	}
	if first != second {
		t.Fatal("filesystem client was not reused")
	}
}

func TestResolveRemotePathUsesSFTPHome(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	cfg := srv.config()

	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	fs, err := sess.(*Session).Filesystem()
	if err != nil {
		t.Fatalf("Filesystem: %v", err)
	}
	got, err := sftpFS{c: fs}.Home(context.Background())
	if err != nil {
		t.Fatalf("resolve home path: %v", err)
	}
	if got != "/" {
		t.Fatalf("home path = %q, want /", got)
	}
}

func TestTerminalsOverflowToExtraConnectionsWhenSessionsAreCapped(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()

	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	connected := srv.handshakes.Load()

	var channels []plugin.Channel
	for i := 0; i < 5; i++ {
		ch, err := sshSess.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		if err != nil {
			t.Fatalf("terminal %d: %v", i+1, err)
		}
		buf := make([]byte, 6)
		if _, err := ch.Read(buf); err != nil || string(buf) != "ready\n" {
			t.Fatalf("terminal %d read %q: %v", i+1, buf, err)
		}
		channels = append(channels, ch)
	}
	if got := srv.handshakes.Load() - connected; got != 2 {
		t.Fatalf("extra handshakes = %d, want 2 overflow connections", got)
	}
	for _, ch := range channels[2:] {
		_ = ch.Close()
	}
	sshSess.poolMu.Lock()
	left := len(sshSess.overflow)
	sshSess.poolMu.Unlock()
	if left != 0 {
		t.Fatalf("overflow connections still open after their terminals closed: %d", left)
	}
	for _, ch := range channels[:2] {
		_ = ch.Close()
	}
}

func openTerminals(t *testing.T, sess *Session, n int) []plugin.Channel {
	t.Helper()
	var channels []plugin.Channel
	for i := 0; i < n; i++ {
		ch, err := sess.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		if err != nil {
			t.Fatalf("terminal %d: %v", i+1, err)
		}
		buf := make([]byte, 6)
		if _, err := ch.Read(buf); err != nil || string(buf) != "ready\n" {
			t.Fatalf("terminal %d read %q: %v", i+1, buf, err)
		}
		channels = append(channels, ch)
	}
	t.Cleanup(func() {
		for _, ch := range channels {
			_ = ch.Close()
		}
	})
	return channels
}

func TestFilesystemOpensWhenTerminalsFillTheConnection(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	openTerminals(t, sshSess, 2)

	fs, err := sshSess.Filesystem()
	if err != nil {
		t.Fatalf("Filesystem with the primary connection full: %v", err)
	}
	if got, err := (sftpFS{c: fs}).Home(context.Background()); err != nil || got != "/" {
		t.Fatalf("home = %q, %v", got, err)
	}
	openTerminals(t, sshSess, 1)
}

func TestSessionCapIsExplainedOnceEveryConnectionIsFull(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 1
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	openTerminals(t, sshSess, 1+maxOverflowClients)

	_, err = sshSess.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("err = %v, want unavailable", err)
	}
	want := "the server allows only 1 SSH session per connection, and all 5 connections are in use. Close a terminal, or raise MaxSessions in the server's sshd_config"
	if got := plugin.UserMessage(err); got != want {
		t.Fatalf("message = %q\nwant      %q", got, want)
	}
}

func TestReconnectAfterADropRedialsTheDeadConnection(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	dropped := openTerminals(t, sshSess, 1)[0]
	if _, err := sshSess.Filesystem(); err != nil {
		t.Fatalf("Filesystem: %v", err)
	}

	srv.dropConnections()
	if _, err := io.ReadAll(dropped); err == nil || plugin.UserMessage(err) != "the connection to the server was lost" {
		t.Fatalf("dropped terminal ended with %v, want the connection-lost sentence", err)
	}
	select {
	case <-sshSess.primary.dead:
	case <-time.After(5 * time.Second):
		t.Fatal("primary connection not seen as dead")
	}

	openTerminals(t, sshSess, 1)
	fs, err := sshSess.Filesystem()
	if err != nil {
		t.Fatalf("Filesystem after the drop: %v", err)
	}
	if _, err := (sftpFS{c: fs}).Home(context.Background()); err != nil {
		t.Fatalf("home after the drop: %v", err)
	}
}

func openConcurrently(t *testing.T, sess *Session, n int) []plugin.Channel {
	t.Helper()
	channels := make([]plugin.Channel, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			channels[i], errs[i] = sess.OpenChannel(context.Background(), plugin.ChannelRequest{Kind: plugin.StreamTerminal})
		}()
	}
	wg.Wait()
	t.Cleanup(func() {
		for _, ch := range channels {
			if ch != nil {
				_ = ch.Close()
			}
		}
	})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("terminal %d: %v", i+1, err)
		}
	}
	return channels
}

func TestConcurrentOpensPastTheCapStayWithinTheConnectionLimit(t *testing.T) {
	srv := newSSHServer(t)
	srv.maxSessions = 2
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	connected := srv.handshakes.Load()

	openConcurrently(t, sess.(*Session), 8)
	if extra := srv.handshakes.Load() - connected; extra < 3 || extra > maxOverflowClients {
		t.Fatalf("extra connections = %d, want 3..%d", extra, maxOverflowClients)
	}
}

func TestOpensAfterADropShareOneRedial(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: srv.config(), Net: pluginNet{}})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	sshSess := sess.(*Session)
	srv.dropConnections()
	select {
	case <-sshSess.primary.dead:
	case <-time.After(5 * time.Second):
		t.Fatal("primary connection not seen as dead")
	}
	before := srv.handshakes.Load()

	openConcurrently(t, sshSess, 6)
	if got := srv.handshakes.Load() - before; got != 1 {
		t.Fatalf("redials = %d, want 1 shared by every open", got)
	}
}
