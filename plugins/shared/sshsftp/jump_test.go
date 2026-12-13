package sshsftp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// recordingNet dials directly and records every address the gateway dialed.
type recordingNet struct {
	mu    sync.Mutex
	addrs []string
}

func (r *recordingNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	r.mu.Lock()
	r.addrs = append(r.addrs, addr)
	r.mu.Unlock()
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (*recordingNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func (r *recordingNet) dialed() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.addrs...)
}

func behindJump(target, jump *sshTestServer) map[string]any {
	config := target.config()
	port, _ := strconv.Atoi(jump.Port)
	config[jumpEnabledField] = true
	config[jumpHostField] = jump.Host
	config[jumpPortField] = port
	// The full key needs one handshake; a fingerprint tries each key family.
	config[jumpHostKeyField] = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(jump.PublicKey)))
	return config
}

func connectConfig(t *testing.T, config map[string]any, dialer plugin.NetTransport) (*Session, error) {
	t.Helper()
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: config, Net: dialer})
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = sess.Close() })
	return sess.(*Session), nil
}

func TestConnectsThroughAJumpHostOnly(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	dialer := &recordingNet{}
	config := behindJump(target, jump)
	config[hostKeyField] = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(target.PublicKey)))
	s, err := connectConfig(t, config, dialer)
	if err != nil {
		t.Fatal(err)
	}
	openTerminals(t, s, 2)
	if _, err := s.Filesystem(); err != nil {
		t.Fatalf("file browser through the jump host: %v", err)
	}
	jumpAddr := net.JoinHostPort(jump.Host, jump.Port)
	for _, addr := range dialer.dialed() {
		if addr != jumpAddr {
			t.Fatalf("the gateway dialed %s itself; only the jump host %s may be dialed", addr, jumpAddr)
		}
	}
	if got := jump.handshakes.Load(); got != 1 {
		t.Fatalf("jump handshakes = %d, want one shared jump connection", got)
	}
	if got := target.handshakes.Load(); got != 1 {
		t.Fatalf("target handshakes = %d, want 1", got)
	}
}

func TestJumpHostKeyIsPinned(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	config := behindJump(target, jump)
	config[jumpHostKeyField] = ssh.FingerprintSHA256(target.PublicKey)
	_, err := connectConfig(t, config, pluginNet{})
	var untrusted *plugin.UntrustedError
	if !errors.As(err, &untrusted) || !untrusted.Challenge.Mismatch || untrusted.Challenge.Field != jumpHostKeyField {
		t.Fatalf("connect with a wrong jump host key = %v, want a jump_host_key mismatch", err)
	}
	if !strings.Contains(err.Error(), "jump host host key changed") {
		t.Fatalf("error = %q, want it to name the jump host", err)
	}
	if got := target.handshakes.Load(); got != 0 {
		t.Fatalf("the server was contacted through an untrusted jump host (%d handshakes)", got)
	}
}

// With the server not yet pinned, a wrong jump key must still read as a
// possible interception of the jump host, not as an unreachable server.
func TestWrongJumpKeyWithAnUnpinnedServerIsAMismatch(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	config := behindJump(target, jump)
	config[jumpHostKeyField] = ssh.FingerprintSHA256(target.PublicKey)
	config[hostKeyField] = ""
	_, err := connectConfig(t, config, pluginNet{})
	var untrusted *plugin.UntrustedError
	if !errors.As(err, &untrusted) || !untrusted.Challenge.Mismatch || untrusted.Challenge.Field != jumpHostKeyField {
		t.Fatalf("connect with a wrong jump key and no server pin = %v, want a jump_host_key mismatch", err)
	}
	if errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("a jump key mismatch reads as unavailable: %v", err)
	}
	if got := target.handshakes.Load(); got != 0 {
		t.Fatalf("the server was contacted through an untrusted jump host (%d handshakes)", got)
	}
}

func TestServerKeyBehindAJumpHostIsTrustedOnFirstConnect(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	config := behindJump(target, jump)
	config[hostKeyField] = ""
	_, err := connectConfig(t, config, pluginNet{})
	var untrusted *plugin.UntrustedError
	if !errors.As(err, &untrusted) || untrusted.Challenge.Mismatch || untrusted.Challenge.Field != hostKeyField {
		t.Fatalf("first connect without a server pin = %v, want a host_key trust challenge", err)
	}
	if untrusted.Challenge.Value != ssh.FingerprintSHA256(target.PublicKey) {
		t.Fatalf("challenge value = %q, want the server's fingerprint", untrusted.Challenge.Value)
	}
	if strings.Contains(untrusted.Challenge.Description, "jump host") {
		t.Fatalf("challenge describes the jump host instead of the server: %q", untrusted.Challenge.Description)
	}
	config[hostKeyField] = untrusted.Challenge.Value
	s, err := connectConfig(t, config, pluginNet{})
	if err != nil {
		t.Fatalf("connect after trusting the key: %v", err)
	}
	openTerminals(t, s, 1)
}

func TestServerKeyWithoutAJumpHostStaysRequired(t *testing.T) {
	target := newSSHServer(t)
	defer target.Close()
	config := target.config()
	config[hostKeyField] = ""
	if _, err := connectConfig(t, config, pluginNet{}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("connect without a pin and without a jump host = %v, want invalid input", err)
	}
}

func TestJumpHostThatRefusesForwardingSaysSo(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	jump.noForwarding.Store(true)
	_, err := connectConfig(t, behindJump(target, jump), pluginNet{})
	if err == nil || !strings.Contains(err.Error(), "AllowTcpForwarding") {
		t.Fatalf("connect through a jump host refusing forwarding = %v, want an AllowTcpForwarding hint", err)
	}
}

func TestJumpHostWithItsOwnLogin(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	config := behindJump(target, jump)
	config[jumpAuthField] = jumpAuthPassword
	config[jumpUserField] = "u"
	config[jumpPasswordField] = "wrong"
	if _, err := connectConfig(t, config, pluginNet{}); err == nil || !strings.Contains(err.Error(), "jump host") {
		t.Fatalf("connect with a wrong jump password = %v, want an error naming the jump host", err)
	}
	config[jumpPasswordField] = "p"
	s, err := connectConfig(t, config, pluginNet{})
	if err != nil {
		t.Fatalf("connect with the jump host's own login: %v", err)
	}
	openTerminals(t, s, 1)
}

func TestReconnectsThroughTheJumpHostAfterADrop(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	s, err := connectConfig(t, behindJump(target, jump), pluginNet{})
	if err != nil {
		t.Fatal(err)
	}
	jump.dropConnections()
	waitDead(t, s)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ch, err := s.OpenChannel(ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal})
	if err != nil {
		t.Fatalf("open after the jump connection dropped: %v", err)
	}
	_ = ch.Close()
	if got := jump.handshakes.Load(); got != 2 {
		t.Fatalf("jump handshakes = %d, want one redial", got)
	}
}

func TestClosingTheSessionClosesTheJumpConnection(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	s, err := connectConfig(t, behindJump(target, jump), pluginNet{})
	if err != nil {
		t.Fatal(err)
	}
	s.jump.mu.Lock()
	pc := s.jump.current
	s.jump.mu.Unlock()
	_ = s.Close()
	select {
	case <-pc.dead:
	case <-time.After(5 * time.Second):
		t.Fatal("the jump connection outlived the session")
	}
}

func TestProbesTheJumpHostKey(t *testing.T) {
	jump, target := newSSHServer(t), newSSHServer(t)
	defer jump.Close()
	defer target.Close()
	config := behindJump(target, jump)
	delete(config, jumpHostKeyField)
	res, err := ProbeHostKey(context.Background(), plugin.ProbeRequest{Field: jumpHostKeyField, Config: config, Net: pluginNet{}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Match != plugin.ProbeMatchNew || !strings.Contains(res.Value.(string), jump.PublicKey.Type()) {
		t.Fatalf("jump host probe = %+v", res)
	}
	if res.Details[0].Value != ssh.FingerprintSHA256(jump.PublicKey) {
		t.Fatalf("jump host probe fingerprint = %q, want the jump host's", res.Details[0].Value)
	}
	_, err = ProbeHostKey(context.Background(), plugin.ProbeRequest{Field: hostKeyField, Config: config, Net: pluginNet{}})
	if !errors.Is(err, plugin.ErrInvalidInput) || len(plugin.FieldErrorsFrom(err)) != 1 {
		t.Fatalf("probing the server behind a jump host = %v, want a field error explaining why not", err)
	}
}

func TestNoAgentForwardingIsEverRequested(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	s, err := connectConfig(t, srv.config(), pluginNet{})
	if err != nil {
		t.Fatal(err)
	}
	openTerminals(t, s, 1)
	requests := srv.requests()
	if len(requests) == 0 {
		t.Fatal("no session requests were recorded")
	}
	for _, req := range requests {
		if strings.Contains(req, "agent") || strings.Contains(req, "x11") {
			t.Fatalf("the client sent %q; agent and X11 forwarding must stay off", req)
		}
	}
}
