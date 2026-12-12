package sshsftp

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// hostKeyFamilies are the host key algorithm sets a server may hold one key
// for, in the order a fingerprint pin is tried and a fresh key is offered.
// Go's client otherwise negotiates ECDSA first, so a pinned Ed25519 or RSA key
// would look like a changed server.
var hostKeyFamilies = [][]string{
	{ssh.KeyAlgoED25519},
	{ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521},
	{ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA},
}

// hostKeyAlgorithms lists the algorithms that make the server present key.
func hostKeyAlgorithms(key ssh.PublicKey) []string {
	if key.Type() == ssh.KeyAlgoRSA {
		return hostKeyFamilies[2]
	}
	return []string{key.Type()}
}

// hostKeyPin is a parsed pin: the full key when one was given, and always its
// SHA256 fingerprint.
type hostKeyPin struct {
	key         ssh.PublicKey
	fingerprint string
}

// pinnedHostKey parses a pinned host key given as an OpenSSH public key (with
// or without comment), a known_hosts line, or a SHA256 fingerprint.
func pinnedHostKey(raw string) (ssh.PublicKey, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", fmt.Errorf("%w: ssh host key is required", plugin.ErrInvalidInput)
	}
	if strings.HasPrefix(raw, "SHA256:") {
		return nil, raw, nil
	}
	if marker, _, key, _, _, err := ssh.ParseKnownHosts([]byte(raw)); err == nil {
		if marker != "" {
			return nil, "", fmt.Errorf("%w: a known_hosts %s line cannot be pinned as the host key", plugin.ErrInvalidInput, marker)
		}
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

func parseHostKeyPin(raw string) (hostKeyPin, error) {
	key, fingerprint, err := pinnedHostKey(raw)
	return hostKeyPin{key: key, fingerprint: fingerprint}, err
}

// algorithmSets returns the host key algorithm sets to offer, one handshake
// each: only the pinned key's type for a full key, every family for a
// fingerprint.
func (p hostKeyPin) algorithmSets() [][]string {
	if p.key != nil {
		return [][]string{hostKeyAlgorithms(p.key)}
	}
	return hostKeyFamilies
}

func (p hostKeyPin) matches(presented ssh.PublicKey) bool {
	return subtle.ConstantTimeCompare([]byte(ssh.FingerprintSHA256(presented)), []byte(p.fingerprint)) == 1
}

func (p hostKeyPin) check(presented ssh.PublicKey) error {
	if p.matches(presented) {
		return nil
	}
	return &hostKeyChangedError{expected: p.fingerprint, got: ssh.FingerprintSHA256(presented)}
}

type hostKeyChangedError struct {
	expected string
	got      string
}

func (e *hostKeyChangedError) Error() string {
	if e.got == "" {
		return fmt.Sprintf("server host key changed: expected %s, but the server no longer offers a key of that type; fetch and review the host key in the connection settings", e.expected)
	}
	return fmt.Sprintf("server host key changed: expected %s, got %s; fetch and review the host key in the connection settings", e.expected, e.got)
}

func (e *hostKeyChangedError) Unwrap() error { return plugin.ErrUnauthorized }

func noCommonHostKeyAlgorithm(err error) bool {
	return err != nil && strings.Contains(err.Error(), "no common algorithm for host key")
}

// matchPinnedHostKeys reports how the pin relates to the keys the server
// presented, and which key to offer: the pinned one when it is among them.
func matchPinnedHostKeys(raw string, keys []ssh.PublicKey) (plugin.ProbeMatch, ssh.PublicKey) {
	if strings.TrimSpace(raw) == "" {
		return plugin.ProbeMatchNew, keys[0]
	}
	pin, err := parseHostKeyPin(raw)
	if err != nil {
		return plugin.ProbeMatchNew, keys[0]
	}
	if i := slices.IndexFunc(keys, pin.matches); i >= 0 {
		return plugin.ProbeMatchSame, keys[i]
	}
	return plugin.ProbeMatchChanged, keys[0]
}
