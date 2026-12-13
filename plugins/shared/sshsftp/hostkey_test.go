package sshsftp

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestProbeHostKeyReturnsPinnableKey(t *testing.T) {
	srv := newSSHServer(t)
	defer srv.Close()
	port, _ := strconv.Atoi(srv.Port)

	res, err := ProbeHostKey(context.Background(), plugin.ProbeRequest{
		Field:  hostKeyField,
		Config: map[string]any{"host": srv.Host, "port": float64(port)},
		Net:    pluginNet{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Details[0].Value != ssh.FingerprintSHA256(srv.PublicKey) {
		t.Fatalf("fingerprint = %q", res.Details[0].Value)
	}

	cfg := srv.config()
	cfg["host_key"] = res.Value
	sess, err := Connect(context.Background(), plugin.ConnectConfig{Config: cfg, Net: pluginNet{}})
	if err != nil {
		t.Fatalf("connect with probed key: %v", err)
	}
	_ = sess.Close()
}

func TestProbeHostKeyNeedsHost(t *testing.T) {
	_, err := ProbeHostKey(context.Background(), plugin.ProbeRequest{Field: hostKeyField, Config: map[string]any{}, Net: pluginNet{}})
	if got := plugin.FieldErrorsFrom(err); len(got) != 1 || got[0].Field != "host" {
		t.Fatalf("errors = %#v (%v)", got, err)
	}
}

func TestProbeHostKeyUnreachable(t *testing.T) {
	_, err := ProbeHostKey(context.Background(), plugin.ProbeRequest{
		Field: hostKeyField, Config: map[string]any{"host": "127.0.0.1", "port": float64(1)}, Net: pluginNet{},
	})
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// A changed host key is trusted through the trust challenge, which may only
// write to a pin field whose validators accept the presented fingerprint.
func TestHostKeyFieldTakesATrustedFingerprint(t *testing.T) {
	f := HostKeyField()
	if !f.Pin {
		t.Fatal("host_key must be a pin field so a trust challenge can store it")
	}
	only := plugin.Schema{Groups: []plugin.Group{{Fields: []plugin.Field{f}}}}
	if err := only.ValidateValues(map[string]any{hostKeyField: "SHA256:" + strings.Repeat("A", 43)}, nil); err != nil {
		t.Fatalf("presented fingerprint rejected: %v", err)
	}
}
