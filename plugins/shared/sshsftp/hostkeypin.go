package sshsftp

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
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
	// field is the config field holding the pin, which a trust card updates.
	field string
}

// pinnedHostKey parses a pinned host key given as an OpenSSH public key (with
// or without comment), a known_hosts line, or a SHA256 fingerprint.
func pinnedHostKey(raw string) (ssh.PublicKey, string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, "", fmt.Errorf("%w: ssh host key is required", plugin.ErrInvalidInput)
	}
	if digest, ok := strings.CutPrefix(raw, "SHA256:"); ok {
		if sum, err := base64.RawStdEncoding.DecodeString(digest); err != nil || len(sum) != sha256.Size {
			return nil, "", fmt.Errorf("%w: a SHA256 host key fingerprint needs 43 base64 characters after the SHA256: prefix", plugin.ErrInvalidInput)
		}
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
		return nil, "", errUnrecognizedHostKey
	}
	if key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(raw)); err == nil {
		return key, ssh.FingerprintSHA256(key), nil
	}
	return nil, "", errUnrecognizedHostKey
}

var errUnrecognizedHostKey = fmt.Errorf("%w: the host key must be an OpenSSH public key, a known_hosts line or a SHA256 fingerprint", plugin.ErrInvalidInput)

// CheckHostKeyConfig reports an unusable or missing pinned host key as a
// field error, so the form shows it on save instead of the connection failing
// later. Behind a jump host the target cannot be probed from the form, so its
// key may be left empty and is trusted on the first connect instead.
func CheckHostKeyConfig(config map[string]any) []plugin.FieldError {
	var errs []plugin.FieldError
	jump := jumpEnabled(config)
	for _, field := range []string{hostKeyField, jumpHostKeyField} {
		if field == jumpHostKeyField && !jump {
			continue
		}
		raw, _ := config[field].(string)
		if strings.TrimSpace(raw) == "" {
			if field == jumpHostKeyField || !jump {
				errs = append(errs, plugin.FieldError{Field: field, Path: field, Message: "Fetch and trust the host key, or paste it."})
			}
			continue
		}
		if _, err := parseHostKeyPin(raw); err != nil {
			message := strings.TrimPrefix(err.Error(), plugin.ErrInvalidInput.Error()+": ")
			message = strings.ToUpper(message[:1]) + message[1:] + "."
			errs = append(errs, plugin.FieldError{Field: field, Path: field, Message: message})
		}
	}
	return errs
}

func parseHostKeyPin(raw string) (hostKeyPin, error) {
	return parseHostKeyPinFor(hostKeyField, raw)
}

func parseHostKeyPinFor(field, raw string) (hostKeyPin, error) {
	key, fingerprint, err := pinnedHostKey(raw)
	return hostKeyPin{key: key, fingerprint: fingerprint, field: field}, err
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
	return &hostKeyChangedError{expected: p.fingerprint, got: ssh.FingerprintSHA256(presented), keyType: presented.Type(), field: p.field}
}

type hostKeyChangedError struct {
	expected string
	got      string
	keyType  string
	field    string
}

func (e *hostKeyChangedError) configField() string {
	if e.field == "" {
		return hostKeyField
	}
	return e.field
}

func (e *hostKeyChangedError) subject() string {
	if e.configField() == jumpHostKeyField {
		return "jump host"
	}
	return "server"
}

func (e *hostKeyChangedError) Error() string {
	if e.got == "" {
		return fmt.Sprintf("%s host key changed: expected %s, but the %s no longer offers a key of that type; fetch and review the host key in the connection settings", e.subject(), e.expected, e.subject())
	}
	return fmt.Sprintf("%s host key changed: expected %s, got %s; fetch and review the host key in the connection settings", e.subject(), e.expected, e.got)
}

// Unwrap exposes the change as an identity mismatch, so it is reported as a
// possible interception with the trust flow, never as a rejected login.
func (e *hostKeyChangedError) Unwrap() error {
	return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
		Field:       e.configField(),
		Value:       e.got,
		Expected:    e.expected,
		Kind:        "host key",
		Mismatch:    true,
		Description: e.hint(),
	}}
}

// hint names the presented key type and the file holding it on the server,
// so the admin compares the same key; with no key presented there is nothing
// to compare.
func (e *hostKeyChangedError) hint() string {
	if e.got == "" {
		return ""
	}
	family := hostKeyFile(e.keyType)
	return fmt.Sprintf("The %s now presents its %s key. Compare this fingerprint with that key on the %s: ssh-keygen -lf /etc/ssh/ssh_host_%s_key.pub", e.subject(), e.keyType, e.subject(), family)
}

func hostKeyFile(keyType string) string {
	switch {
	case strings.Contains(keyType, "ed25519"):
		return "ed25519"
	case strings.HasPrefix(keyType, "ecdsa"):
		return "ecdsa"
	default:
		return "rsa"
	}
}

func noCommonHostKeyAlgorithm(err error) bool {
	var negotiation *ssh.AlgorithmNegotiationError
	return errors.As(err, &negotiation) && negotiation.What == "host key"
}

// withPreferredFamily moves the key family containing key's type to the front,
// so a fingerprint pin whose key was seen before needs one handshake.
func withPreferredFamily(sets [][]string, key ssh.PublicKey) [][]string {
	i := slices.IndexFunc(sets, func(set []string) bool { return slices.Contains(set, key.Type()) })
	if i <= 0 {
		return sets
	}
	out := append([][]string{sets[i]}, sets[:i]...)
	return append(out, sets[i+1:]...)
}

var hostKeyStorage = plugin.ConnectionStorage("ssh_host_key")

// rememberedHostKey returns the full key last matched for a fingerprint pin
// on this connection, if it still matches the pin.
func rememberedHostKey(ctx context.Context, storage plugin.Storage, pin hostKeyPin) ssh.PublicKey {
	if storage == nil || pin.key != nil {
		return nil
	}
	item, err := storage.Get(ctx, hostKeyStorage, pin.fingerprint)
	if err != nil {
		return nil
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey(item.Value)
	if err != nil || !pin.matches(key) {
		return nil
	}
	return key
}

func rememberHostKey(ctx context.Context, storage plugin.Storage, pin hostKeyPin, key ssh.PublicKey) {
	if storage == nil || pin.key != nil || key == nil {
		return
	}
	_, _ = storage.Put(ctx, hostKeyStorage.Collection, plugin.StorageItem{
		Key:         pin.fingerprint,
		Value:       ssh.MarshalAuthorizedKey(key),
		ContentType: "text/plain",
	})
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
