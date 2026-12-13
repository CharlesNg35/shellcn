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
	hostKeyField = "host_key"
	probeTimeout = 10 * time.Second
)

// HostKeyField declares the always-required pinned host key with a
// trust-on-first-use probe: the form fetches the server key, shows its
// fingerprint, and pins it once the user confirms.
//
// It is required on save by CheckHostKeyConfig rather than the schema: behind
// a jump host the form cannot reach the server, so its key is trusted on the
// first connect instead.
func HostKeyField() plugin.Field {
	return plugin.Field{
		Key: hostKeyField, Label: "Host key", Type: plugin.FieldTextarea, Pin: true,
		Placeholder: "ssh-ed25519 AAAA… or SHA256:…",
		Help:        "The server's key is pinned so a changed or spoofed server is refused. Fetch it and compare the fingerprint with one from a trusted source, or paste an OpenSSH public key, known_hosts line, or SHA256 fingerprint. Behind a jump host, leave it empty to review and trust the key on the first connect.",
		Probe: &plugin.FieldProbe{
			Label: "Fetch host key", ConfirmLabel: "Trust and pin",
			Requires: []string{"host"}, Target: []string{"host", "port"},
		},
	}
}

var errHostKeySeen = errors.New("host key captured")

// ProbeHostKey connects to the configured SSH server only far enough to read
// its host key; no authentication is attempted.
func ProbeHostKey(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	hostField, portField := "host", "port"
	switch req.Field {
	case hostKeyField:
		if jumpEnabled(req.Config) {
			// Reaching the server needs the jump host's login, which a probe
			// never carries.
			return plugin.ProbeResult{}, &plugin.ValidationError{Fields: []plugin.FieldError{{
				Field: hostKeyField, Path: hostKeyField,
				Message: "Behind a jump host the server's key can't be fetched here. Paste it, or leave it empty to review and trust it on the first connect.",
			}}}
		}
	case jumpHostKeyField:
		hostField, portField = jumpHostField, jumpPortField
	default:
		return plugin.ProbeResult{}, fmt.Errorf("%w: field %q cannot be probed", plugin.ErrInvalidInput, req.Field)
	}
	host, _ := req.Config[hostField].(string)
	host = strings.TrimSpace(host)
	if host == "" {
		return plugin.ProbeResult{}, &plugin.ValidationError{Fields: []plugin.FieldError{{Field: hostField, Path: hostField, Message: "Enter the host first."}}}
	}
	port := defaultPort
	if n, ok := (plugin.ConnectConfig{Config: req.Config}).Int(portField); ok && n > 0 {
		port = n
	}
	if port > 65535 {
		return plugin.ProbeResult{}, &plugin.ValidationError{Fields: []plugin.FieldError{{Field: portField, Path: portField, Message: "Must be at most 65535."}}}
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	keys, err := presentedHostKeys(ctx, req.Net, addr)
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	pinned, _ := req.Config[req.Field].(string)
	match, offered := matchPinnedHostKeys(pinned, keys)
	offeredFingerprint := ssh.FingerprintSHA256(offered)
	details := []plugin.ProbeDetail{{Label: offered.Type(), Value: offeredFingerprint}}
	for _, k := range keys {
		if fp := ssh.FingerprintSHA256(k); fp != offeredFingerprint {
			details = append(details, plugin.ProbeDetail{Label: k.Type(), Value: fp})
		}
	}
	summary := fmt.Sprintf("%s presented a %s host key.", addr, offered.Type())
	if len(keys) > 1 {
		summary = fmt.Sprintf("%s presented %d host keys. The %s key will be pinned; any of them can be compared with a trusted source.", addr, len(keys), offered.Type())
	}
	return plugin.ProbeResult{
		Match:   match,
		Value:   strings.TrimSpace(string(ssh.MarshalAuthorizedKey(offered))),
		Summary: summary,
		Details: details,
	}, nil
}

// presentedHostKeys reads every host key the server holds, one handshake per
// key family, without authenticating.
func presentedHostKeys(ctx context.Context, dialer plugin.NetTransport, addr string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	var lastErr error
	for _, algorithms := range hostKeyFamilies {
		key, err := presentedHostKey(ctx, dialer, addr, algorithms)
		if key != nil {
			keys = append(keys, key)
			continue
		}
		var untrusted *plugin.UntrustedError
		if errors.Is(err, plugin.ErrUnavailable) || errors.As(err, &untrusted) {
			return nil, err
		}
		lastErr = err
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("%w: %s did not complete an SSH handshake: %v", plugin.ErrUnavailable, addr, lastErr) //nolint:errorlint // no family completing a handshake is unreachable whatever each probe failed with
	}
	return keys, nil
}

func presentedHostKey(ctx context.Context, dialer plugin.NetTransport, addr string, algorithms []string) (ssh.PublicKey, error) {
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		// A jump host whose key does not match is a possible interception,
		// reported through the trust flow rather than as a connectivity error.
		var untrusted *plugin.UntrustedError
		if errors.As(err, &untrusted) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: could not reach %s: %w", plugin.ErrUnavailable, addr, err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	var key ssh.PublicKey
	_, _, _, err = ssh.NewClientConn(conn, addr, &ssh.ClientConfig{
		User:              "shellcn-probe",
		HostKeyAlgorithms: algorithms,
		HostKeyCallback: func(_ string, _ net.Addr, k ssh.PublicKey) error {
			key = k
			return errHostKeySeen
		},
		Timeout: probeTimeout,
	})
	return key, err
}
