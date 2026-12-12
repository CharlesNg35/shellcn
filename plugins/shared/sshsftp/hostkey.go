package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	hostKeyField     = "host_key"
	hostKeyModeField = "host_key_verification"
	probeTimeout     = 10 * time.Second
)

// HostKeyFields declares host key verification with a trust-on-first-use
// probe: the form fetches the server key, shows its fingerprint, and pins it
// once the user confirms.
func HostKeyFields() []plugin.Field {
	pinned := &plugin.Condition{AllOf: []plugin.Rule{{Field: hostKeyModeField, Op: plugin.OpEq, Value: "pinned"}}}
	return []plugin.Field{
		{Key: hostKeyModeField, Label: "Host key verification", Type: plugin.FieldSelect, Required: true, Default: "pinned", Options: []plugin.Option{
			{Label: "Verify pinned host key", Value: "pinned"},
			{Label: "Do not verify (unsafe)", Value: "insecure"},
		}, Help: "Pin the server's host key so a changed or spoofed server is refused. Disable verification only for disposable or already isolated hosts."},
		{
			Key: hostKeyField, Label: "Pinned host key", Type: plugin.FieldTextarea, Required: true,
			Placeholder: "ssh-ed25519 AAAA… or SHA256:…",
			Help:        "Fetch the key from the server and compare its fingerprint with the one your administrator published, or paste an OpenSSH public key, known_hosts line, or SHA256 fingerprint.",
			VisibleWhen: pinned,
			Probe: &plugin.FieldProbe{
				Label: "Fetch host key", ConfirmLabel: "Trust and pin",
				Requires: []string{"host"}, Target: []string{"host", "port"},
			},
		},
	}
}

var errHostKeySeen = errors.New("host key captured")

// ProbeHostKey connects to the configured SSH server only far enough to read
// its host key; no authentication is attempted.
func ProbeHostKey(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	if req.Field != hostKeyField {
		return plugin.ProbeResult{}, fmt.Errorf("%w: field %q cannot be probed", plugin.ErrInvalidInput, req.Field)
	}
	host, _ := req.Config["host"].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		return plugin.ProbeResult{}, &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "host", Path: "host", Message: "Enter the host first."}}}
	}
	port := defaultPort
	if n, ok := (plugin.ConnectConfig{Config: req.Config}).Int("port"); ok && n > 0 {
		port = n
	}
	if port > 65535 {
		return plugin.ProbeResult{}, &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "port", Path: "port", Message: "Must be at most 65535."}}}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	conn, err := req.Net.DialContext(ctx, "tcp", addr)
	if err != nil {
		return plugin.ProbeResult{}, fmt.Errorf("%w: could not reach %s: %v", plugin.ErrUnavailable, addr, err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var key ssh.PublicKey
	cfg := &ssh.ClientConfig{
		User: "shellcn-probe",
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			key = k
			return errHostKeySeen
		},
		Timeout: probeTimeout,
	}
	_, _, _, err = ssh.NewClientConn(conn, addr, cfg)
	if key == nil {
		return plugin.ProbeResult{}, fmt.Errorf("%w: %s did not complete an SSH handshake: %v", plugin.ErrUnavailable, addr, err)
	}
	pinned, _ := req.Config[hostKeyField].(string)
	return plugin.ProbeResult{
		Match:   matchPinnedHostKey(pinned, key),
		Value:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))),
		Summary: fmt.Sprintf("%s presented a %s host key.", addr, key.Type()),
		Details: []plugin.ProbeDetail{
			{Label: "Fingerprint", Value: ssh.FingerprintSHA256(key)},
			{Label: "Key type", Value: key.Type()},
		},
	}, nil
}
