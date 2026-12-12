package sshsftp

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func probeWithPin(t *testing.T, srv *sshTestServer, pinned string) plugin.ProbeResult {
	t.Helper()
	port, _ := strconv.Atoi(srv.Port)
	res, err := ProbeHostKey(context.Background(), plugin.ProbeRequest{
		Field:  hostKeyField,
		Config: map[string]any{"host": srv.Host, "port": float64(port), hostKeyField: pinned},
		Net:    pluginNet{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func otherHostKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func authorizedLine(key ssh.PublicKey) string {
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func TestProbeHostKeyMatchesPinnedKeyByIdentity(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	line := authorizedLine(srv.PublicKey)
	same := map[string]string{
		"authorized key":      line,
		"with comment":        line + " root@prod-web",
		"known_hosts":         "[" + srv.Host + "]:" + srv.Port + " " + line,
		"sha256 fingerprint":  ssh.FingerprintSHA256(srv.PublicKey),
		"surrounding newline": "\n" + line + "\n",
	}
	for name, pinned := range same {
		if got := probeWithPin(t, srv, pinned).Match; got != plugin.ProbeMatchSame {
			t.Errorf("%s: match = %q, want same", name, got)
		}
	}
	if got := probeWithPin(t, srv, authorizedLine(otherHostKey(t))).Match; got != plugin.ProbeMatchChanged {
		t.Errorf("different key: match = %q, want changed", got)
	}
	if got := probeWithPin(t, srv, "").Match; got != plugin.ProbeMatchNew {
		t.Errorf("empty pin: match = %q, want new", got)
	}
	if got := probeWithPin(t, srv, "not a key").Match; got != plugin.ProbeMatchChanged {
		t.Errorf("unparsable pin: match = %q, want changed", got)
	}
}

func TestConnectRejectsWrongPinnedHostKey(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	cfg := srv.config()
	cfg["host_key_verification"] = "pinned"
	cfg["host_key"] = authorizedLine(otherHostKey(t))
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err == nil {
		_ = sess.Close()
		t.Fatal("connect with a wrong pinned key succeeded")
	}
	if !errors.Is(err, plugin.ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
}
