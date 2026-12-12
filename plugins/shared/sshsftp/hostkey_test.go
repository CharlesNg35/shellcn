package sshsftp

import (
	"context"
	"errors"
	"strconv"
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
	cfg["host_key_verification"] = "pinned"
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
