package sshsftp

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"errors"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// multiKeyServer presents RSA, ECDSA and Ed25519 host keys like a stock
// OpenSSH server; Go's client prefers ECDSA unless told otherwise.
func multiKeyServer(t *testing.T) (*sshTestServer, map[string]ssh.PublicKey) {
	t.Helper()
	_, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ecPriv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	edSigner, err := ssh.NewSignerFromKey(edPriv)
	if err != nil {
		t.Fatal(err)
	}
	ecSigner, err := ssh.NewSignerFromKey(ecPriv)
	if err != nil {
		t.Fatal(err)
	}
	srv := newSSHServer(t, ecSigner, edSigner)
	return srv, map[string]ssh.PublicKey{
		"rsa":     srv.PublicKey,
		"ecdsa":   ecSigner.PublicKey(),
		"ed25519": edSigner.PublicKey(),
	}
}

func connectWithPin(srv *sshTestServer, pin string) error {
	cfg := srv.config()
	cfg[hostKeyField] = pin
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err == nil {
		_ = sess.Close()
	}
	return err
}

func TestConnectAcceptsAnyPinnedKeyOfAMultiKeyServer(t *testing.T) {
	srv, keys := multiKeyServer(t)
	defer srv.Close()
	for name, key := range keys {
		for form, pin := range map[string]string{
			"key":         authorizedLine(key),
			"fingerprint": ssh.FingerprintSHA256(key),
			"known_hosts": "[" + srv.Host + "]:" + srv.Port + " " + authorizedLine(key),
		} {
			if err := connectWithPin(srv, pin); err != nil {
				t.Errorf("%s %s: connect: %v", name, form, err)
			}
		}
	}
}

func TestProbeListsEveryHostKeyAndMatchesAnyPinnedOne(t *testing.T) {
	srv, keys := multiKeyServer(t)
	defer srv.Close()

	res := probeWithPin(t, srv, ssh.FingerprintSHA256(keys["ed25519"]))
	if res.Match != plugin.ProbeMatchSame {
		t.Fatalf("ed25519 fingerprint pin: match = %q, want same", res.Match)
	}
	if res.Value != authorizedLine(keys["ed25519"]) {
		t.Fatalf("value = %q, want the pinned ed25519 key", res.Value)
	}
	if len(res.Details) != len(keys) {
		t.Fatalf("details = %+v, want one per host key", res.Details)
	}
	for name, key := range keys {
		found := false
		for _, d := range res.Details {
			if d.Label == key.Type() && d.Value == ssh.FingerprintSHA256(key) {
				found = true
			}
		}
		if !found {
			t.Errorf("%s key missing from details %+v", name, res.Details)
		}
	}

	if got := probeWithPin(t, srv, authorizedLine(keys["rsa"])).Match; got != plugin.ProbeMatchSame {
		t.Errorf("rsa key pin: match = %q, want same", got)
	}

	fresh := probeWithPin(t, srv, "")
	if fresh.Match != plugin.ProbeMatchNew || fresh.Value != authorizedLine(keys["ed25519"]) {
		t.Errorf("first fetch should offer the ed25519 key: %+v", fresh)
	}
}

func TestProbeTreatsAnInvalidPinAsNewNotChanged(t *testing.T) {
	srv, _ := multiKeyServer(t)
	defer srv.Close()
	if got := probeWithPin(t, srv, "not a key").Match; got != plugin.ProbeMatchNew {
		t.Fatalf("match = %q, want new", got)
	}
}

func TestConnectExplainsAChangedHostKey(t *testing.T) {
	srv, _ := multiKeyServer(t)
	defer srv.Close()
	other := otherHostKey(t)
	for _, pin := range []string{authorizedLine(other), ssh.FingerprintSHA256(other)} {
		err := connectWithPin(srv, pin)
		if !errors.Is(err, plugin.ErrUnauthorized) {
			t.Fatalf("pin %q: err = %v, want ErrUnauthorized", pin, err)
		}
		msg := err.Error()
		if !strings.Contains(msg, "expected "+ssh.FingerprintSHA256(other)) || !strings.Contains(msg, "got SHA256:") || !strings.Contains(msg, "connection settings") {
			t.Errorf("pin %q: error is not actionable: %v", pin, err)
		}
	}
}

func TestPinRejectsKnownHostsMarkerLines(t *testing.T) {
	line := authorizedLine(otherHostKey(t))
	for _, marker := range []string{"@revoked", "@cert-authority"} {
		if _, _, err := pinnedHostKey(marker + " example.test " + line); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%s line: err = %v, want ErrInvalidInput", marker, err)
		}
	}
}

func TestFingerprintPinRemembersTheMatchedKey(t *testing.T) {
	srv, keys := multiKeyServer(t)
	defer srv.Close()
	storage := newTestPluginStorage()
	connect := func() {
		t.Helper()
		cfg := srv.config()
		cfg[hostKeyField] = ssh.FingerprintSHA256(keys["rsa"])
		sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}, Storage: storage})
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		_ = sess.Close()
	}

	connect()
	if got := srv.handshakes.Load(); got != 3 {
		t.Fatalf("first connect handshakes = %d, want 3 (ed25519, ecdsa, rsa)", got)
	}
	connect()
	if got := srv.handshakes.Load(); got != 4 {
		t.Fatalf("second connect handshakes = %d, want 1 more using the remembered key", got-3)
	}
}

func TestCheckHostKeyConfig(t *testing.T) {
	_, keys := multiKeyServer(t)
	ok := []string{string(ssh.MarshalAuthorizedKey(keys["ed25519"])), ssh.FingerprintSHA256(keys["rsa"])}
	for _, pin := range ok {
		if errs := CheckHostKeyConfig(map[string]any{hostKeyField: pin}); len(errs) != 0 {
			t.Fatalf("%q: errors = %#v", pin, errs)
		}
	}
	if errs := CheckHostKeyConfig(map[string]any{hostKeyField: ""}); len(errs) != 1 || errs[0].Field != hostKeyField {
		t.Fatalf("empty pin without a jump host: errors = %#v", errs)
	}
	behindJump := map[string]any{hostKeyField: "", jumpEnabledField: true, jumpHostKeyField: ssh.FingerprintSHA256(keys["rsa"])}
	if errs := CheckHostKeyConfig(behindJump); len(errs) != 0 {
		t.Fatalf("empty server pin behind a pinned jump host: errors = %#v", errs)
	}
	behindJump[jumpHostKeyField] = ""
	if errs := CheckHostKeyConfig(behindJump); len(errs) != 1 || errs[0].Field != jumpHostKeyField {
		t.Fatalf("unpinned jump host: errors = %#v", errs)
	}
	for _, pin := range []string{"garbage", "SHA256:AAAA", "@cert-authority * " + string(ssh.MarshalAuthorizedKey(keys["ed25519"]))} {
		errs := CheckHostKeyConfig(map[string]any{hostKeyField: pin})
		if len(errs) != 1 || errs[0].Field != hostKeyField || !strings.HasSuffix(errs[0].Message, ".") || strings.Contains(errs[0].Message, "invalid input") {
			t.Fatalf("%q: errors = %#v", pin, errs)
		}
	}
}
