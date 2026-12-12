package sshsftp

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// pinnedHostKey parses a pinned host key given as an OpenSSH public key (with
// or without comment), a known_hosts line, or a SHA256 fingerprint. It returns
// the full key when one was given and always the SHA256 fingerprint.
func pinnedHostKey(raw string) (ssh.PublicKey, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", fmt.Errorf("%w: ssh host key is required", plugin.ErrInvalidInput)
	}
	if strings.HasPrefix(raw, "SHA256:") {
		return nil, raw, nil
	}
	if _, _, key, _, _, err := ssh.ParseKnownHosts([]byte(raw)); err == nil {
		return key, ssh.FingerprintSHA256(key), nil
	} else if !errors.Is(err, io.EOF) {
		if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(raw)); err == nil {
			return key, ssh.FingerprintSHA256(key), nil
		}
		return nil, "", fmt.Errorf("%w: parse ssh host key: %v", plugin.ErrInvalidInput, err)
	}
	if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(raw)); err == nil {
		return key, ssh.FingerprintSHA256(key), nil
	}
	return nil, "", fmt.Errorf("%w: ssh host key must be an OpenSSH public key, known_hosts line, or SHA256 fingerprint", plugin.ErrInvalidInput)
}

func hostKeyCallback(raw string) (ssh.HostKeyCallback, error) {
	key, fingerprint, err := pinnedHostKey(raw)
	if err != nil {
		return nil, err
	}
	if key != nil {
		return ssh.FixedHostKey(key), nil
	}
	return func(_ string, _ net.Addr, presented ssh.PublicKey) error {
		if subtle.ConstantTimeCompare([]byte(ssh.FingerprintSHA256(presented)), []byte(fingerprint)) != 1 {
			return fmt.Errorf("%w: ssh host key fingerprint mismatch", plugin.ErrUnauthorized)
		}
		return nil
	}, nil
}

// matchPinnedHostKey compares the presented key with the pinned value by key
// identity, so a fingerprint or commented line pinning the same key matches.
func matchPinnedHostKey(raw string, presented ssh.PublicKey) plugin.ProbeMatch {
	if strings.TrimSpace(raw) == "" {
		return plugin.ProbeMatchNew
	}
	_, fingerprint, err := pinnedHostKey(raw)
	if err != nil || subtle.ConstantTimeCompare([]byte(fingerprint), []byte(ssh.FingerprintSHA256(presented))) != 1 {
		return plugin.ProbeMatchChanged
	}
	return plugin.ProbeMatchSame
}
