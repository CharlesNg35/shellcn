package sshsftp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"golang.org/x/crypto/ssh"
)

func TestConnectPasswordSucceeds(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()

	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: srv.config(),
		Net:    pluginNet{},
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer func() { _ = sess.Close() }()
	if err := sess.HealthCheck(context.Background()); err != nil {
		t.Fatalf("HealthCheck: %v", err)
	}
}

func TestConnectVerifiesPinnedHostKey(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()

	cfg := srv.config()
	cfg["host_key"] = ssh.FingerprintSHA256(srv.PublicKey)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: cfg,
		Net:    pluginNet{},
	})
	if err != nil {
		t.Fatalf("Connect with matching host key: %v", err)
	}
	_ = sess.Close()

	cfg = srv.config()
	cfg["host_key"] = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	_, err = Connect(context.Background(), plugin.ConnectConfig{
		Config: cfg,
		Net:    pluginNet{},
	})
	if !errors.Is(err, plugin.ErrUnauthorized) {
		t.Fatalf("Connect with mismatched host key error = %v, want ErrUnauthorized", err)
	}
	var untrusted *plugin.UntrustedError
	if !errors.As(err, &untrusted) {
		t.Fatalf("Connect with mismatched host key error = %v, want an identity challenge", err)
	}
	got := untrusted.Challenge
	if !got.Mismatch || got.Field != "host_key" || got.Value != ssh.FingerprintSHA256(srv.PublicKey) ||
		got.Expected != "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA" {
		t.Fatalf("challenge = %+v, want a host_key mismatch from the pinned to the presented fingerprint", got)
	}
	if !strings.Contains(got.Description, srv.PublicKey.Type()) {
		t.Fatalf("hint %q does not name the presented key type %s", got.Description, srv.PublicKey.Type())
	}
}

func TestHostKeyChangeHint(t *testing.T) {
	gone := &hostKeyChangedError{expected: "SHA256:x"}
	if gone.hint() != "" {
		t.Fatalf("no key presented, hint = %q, want none", gone.hint())
	}
	for keyType, file := range map[string]string{
		"ssh-ed25519": "ssh_host_ed25519_key.pub", "ecdsa-sha2-nistp256": "ssh_host_ecdsa_key.pub", "ssh-rsa": "ssh_host_rsa_key.pub",
	} {
		hint := (&hostKeyChangedError{expected: "SHA256:x", got: "SHA256:y", keyType: keyType}).hint()
		if !strings.Contains(hint, keyType) || !strings.Contains(hint, file) {
			t.Fatalf("hint for %s = %q, want the type and %s", keyType, hint, file)
		}
	}
}

func TestConnectRequiresAPinnedHostKey(t *testing.T) {
	base := map[string]any{"host": "example.test", "user": "root", "auth": "password", "password": "pw"}
	opts, err := parseConnectOptions(plugin.ConnectConfig{Config: mergeConfig(base, map[string]any{
		"host_key": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	})})
	if err != nil || opts.HostKey == "" {
		t.Fatalf("pinned host key: opts=%+v err=%v", opts, err)
	}
	for name, extra := range map[string]map[string]any{
		"missing":    {},
		"blank":      {"host_key": "   "},
		"legacy off": {"host_key_verification": "insecure"},
	} {
		if _, err := parseConnectOptions(plugin.ConnectConfig{Config: mergeConfig(base, extra)}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := parseHostKeyPin(""); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("empty pin err = %v, want ErrInvalidInput", err)
	}
}

func mergeConfig(base, extra map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func TestHostKeyPinParsesOpenSSHKeys(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()

	for name, hostKey := range map[string]string{
		"public key":  string(ssh.MarshalAuthorizedKey(srv.PublicKey)),
		"known hosts": srv.Host + " " + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(srv.PublicKey))),
	} {
		t.Run(name, func(t *testing.T) {
			pin, err := parseHostKeyPin(hostKey)
			if err != nil {
				t.Fatalf("parseHostKeyPin: %v", err)
			}
			if err := pin.check(srv.PublicKey); err != nil {
				t.Fatalf("pin rejected matching key: %v", err)
			}
		})
	}

	if _, err := parseHostKeyPin("not-a-key"); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("invalid host key error = %v, want ErrInvalidInput", err)
	}
}

func TestConnectRejectsUnsupportedAgentAuth(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	cfg := srv.config()
	cfg["auth"] = "agent"

	_, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: cfg,
		Net:    pluginNet{},
	})
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("Connect error = %v, want ErrInvalidInput", err)
	}
}

func TestCredentialIdentityOverridesConnectionUser(t *testing.T) {
	opts, err := parseConnectOptions(plugin.ConnectConfig{Config: map[string]any{
		"host":     "example.test",
		"user":     "root",
		"auth":     "stored_password",
		"host_key": "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	}, Credentials: plugin.NewResolvedCredentials(plugin.CredentialBinding{
		Field: CredentialPasswordField,
		Credential: plugin.ResolvedCredential{Kind: CredentialKindSSHPassword, Values: map[string]string{
			"username": "ubuntu",
			"password": "pw",
		}},
	})})
	if err != nil {
		t.Fatalf("parseConnectOptions: %v", err)
	}
	if opts.User != "ubuntu" {
		t.Fatalf("user = %q, want credential identity", opts.User)
	}
	if opts.Password != "pw" || opts.PrivateKey != "" {
		t.Fatal("stored password credential was not injected into password auth material")
	}
}

type pluginNet struct{}

func (pluginNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (pluginNet) HTTP() (string, http.RoundTripper, bool) {
	return "", nil, false
}
