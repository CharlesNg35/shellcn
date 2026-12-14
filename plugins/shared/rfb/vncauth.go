package rfb

import (
	"context"
	"crypto/des" //nolint:gosec // VNC authentication is defined in terms of DES.
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	// HandshakeTimeout bounds the upstream handshake, so a port that accepts TCP
	// but never speaks RFB fails instead of hanging the connect.
	HandshakeTimeout = 10 * time.Second

	maxReasonLength = 64 << 10
	maxNameLength   = 64 << 10
	maxShownReason  = 200
)

var errVersion = errors.New("upstream is not an RFB server")

type deadliner interface {
	SetDeadline(t time.Time) error
}

// DialVNC performs the client-side RFB handshake and authentication against an
// upstream VNC server reachable over conn, bounded by HandshakeTimeout or the
// ctx deadline when conn supports deadlines. On success conn is positioned
// immediately after ServerInit, and the returned bytes are the ServerInit
// message to forward to the browser verbatim.
func DialVNC(ctx context.Context, conn io.ReadWriter, password string) ([]byte, error) {
	if d, ok := conn.(deadliner); ok {
		deadline := time.Now().Add(HandshakeTimeout)
		if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
			deadline = ctxDeadline
		}
		_ = d.SetDeadline(deadline)
		defer func() { _ = d.SetDeadline(time.Time{}) }()
		stop := context.AfterFunc(ctx, plugin.Guard("vnc auth deadline", func() { _ = d.SetDeadline(time.Unix(1, 0)) }))
		defer stop()
	}
	si, err := dialVNC(conn, password)
	if err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return si, err
}

func dialVNC(conn io.ReadWriter, password string) ([]byte, error) {
	version := make([]byte, 12)
	if _, err := io.ReadFull(conn, version); err != nil {
		return nil, fmt.Errorf("read server version: %w", err)
	}
	minor, err := parseVersion(version)
	if err != nil {
		return nil, err
	}
	clientVersion := protocolVersion
	switch {
	case minor < 7:
		clientVersion, minor = "RFB 003.003\n", 3
	case minor == 7:
		clientVersion = "RFB 003.007\n"
	default:
		minor = 8
	}
	if _, err := io.WriteString(conn, clientVersion); err != nil {
		return nil, fmt.Errorf("write client version: %w", err)
	}

	chosen, err := negotiateSecurity(conn, minor, password)
	if err != nil {
		return nil, err
	}
	if chosen == secVNCAuth {
		if err := vncAuth(conn, password); err != nil {
			return nil, err
		}
	}
	if chosen != secNone || minor >= 8 {
		result := make([]byte, 4)
		if _, err := io.ReadFull(conn, result); err != nil {
			return nil, fmt.Errorf("read security result: %w", err)
		}
		if binary.BigEndian.Uint32(result) != 0 {
			return nil, authFailure(conn, minor)
		}
	}

	// ClientInit: shared flag set so other viewers stay connected.
	if _, err := conn.Write([]byte{1}); err != nil {
		return nil, fmt.Errorf("write client init: %w", err)
	}

	// ServerInit: 2 width, 2 height, 16 pixel-format, 4 name-length, then name.
	head := make([]byte, 24)
	if _, err := io.ReadFull(conn, head); err != nil {
		return nil, fmt.Errorf("read server init: %w", err)
	}
	nameLen := binary.BigEndian.Uint32(head[20:24])
	if nameLen > maxNameLength {
		return nil, fmt.Errorf("vnc server name is %d bytes, more than the %d allowed", nameLen, maxNameLength)
	}
	name := make([]byte, nameLen)
	if _, err := io.ReadFull(conn, name); err != nil {
		return nil, fmt.Errorf("read server name: %w", err)
	}
	return append(head, name...), nil
}

func parseVersion(v []byte) (int, error) {
	var major, minor int
	if _, err := fmt.Sscanf(string(v), "RFB %03d.%03d\n", &major, &minor); err != nil || major != 3 {
		return 0, errVersion
	}
	return minor, nil
}

// negotiateSecurity picks the security type. RFB 3.3 has the server dictate a
// single type; 3.7+ offers a list the client chooses from.
func negotiateSecurity(conn io.ReadWriter, minor int, password string) (byte, error) {
	if minor == 3 {
		head := make([]byte, 4)
		if _, err := io.ReadFull(conn, head); err != nil {
			return 0, fmt.Errorf("read security type: %w", err)
		}
		switch t := binary.BigEndian.Uint32(head); t {
		case 0:
			return 0, fmt.Errorf("vnc server rejected connection: %s", readReason(conn))
		case secNone, secVNCAuth:
			if t == secVNCAuth && password == "" {
				return 0, fmt.Errorf("%w: the VNC server requires a password", plugin.ErrUnauthorized)
			}
			return byte(t), nil
		default:
			return 0, fmt.Errorf("vnc server requires unsupported security type %d", t)
		}
	}
	count := make([]byte, 1)
	if _, err := io.ReadFull(conn, count); err != nil {
		return 0, fmt.Errorf("read security count: %w", err)
	}
	if count[0] == 0 {
		return 0, fmt.Errorf("vnc server rejected connection: %s", readReason(conn))
	}
	types := make([]byte, count[0])
	if _, err := io.ReadFull(conn, types); err != nil {
		return 0, fmt.Errorf("read security types: %w", err)
	}
	chosen, err := chooseSecurity(types, password)
	if err != nil {
		return 0, err
	}
	if _, err := conn.Write([]byte{chosen}); err != nil {
		return 0, fmt.Errorf("write security choice: %w", err)
	}
	return chosen, nil
}

func vncAuth(conn io.ReadWriter, password string) error {
	challenge := make([]byte, 16)
	if _, err := io.ReadFull(conn, challenge); err != nil {
		return fmt.Errorf("read vnc challenge: %w", err)
	}
	resp, err := vncAuthResponse(password, challenge)
	if err != nil {
		return err
	}
	if _, err := conn.Write(resp); err != nil {
		return fmt.Errorf("write vnc response: %w", err)
	}
	return nil
}

func chooseSecurity(types []byte, password string) (byte, error) {
	has := func(t byte) bool { return slices.Contains(types, t) }
	if password != "" && has(secVNCAuth) {
		return secVNCAuth, nil
	}
	if has(secNone) {
		return secNone, nil
	}
	if has(secVNCAuth) {
		return 0, fmt.Errorf("%w: the VNC server requires a password", plugin.ErrUnauthorized)
	}
	return 0, fmt.Errorf("vnc server offered no supported security type (offered %v; supported: None, VNC password)", types)
}

// authFailure keeps the server's own reason when RFB 3.8 sends one, so a lockout
// or a session limit is not mistaken for a wrong password.
func authFailure(conn io.Reader, minor int) error {
	if minor >= 8 {
		if reason := displayReason(readReason(conn)); reason != "" && reason != "unknown" {
			return fmt.Errorf("%w: the VNC server refused the login: %s", plugin.ErrUnauthorized, reason)
		}
	}
	return fmt.Errorf("%w: the VNC server rejected the password", plugin.ErrUnauthorized)
}

// displayReason makes an untrusted server reason safe to show on one line.
func displayReason(reason string) string {
	reason = strings.Join(strings.FieldsFunc(reason, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || r == utf8.RuneError
	}), " ")
	if runes := []rune(reason); len(runes) > maxShownReason {
		reason = string(runes[:maxShownReason]) + "…"
	}
	return reason
}

// readReason reads a length-prefixed failure reason, keeping at most
// maxReasonLength bytes of an untrusted length.
func readReason(conn io.Reader) string {
	length := make([]byte, 4)
	if _, err := io.ReadFull(conn, length); err != nil {
		return "unknown"
	}
	n := int64(binary.BigEndian.Uint32(length))
	msg, err := io.ReadAll(io.LimitReader(conn, min(n, maxReasonLength)))
	if err != nil {
		return "unknown"
	}
	return string(msg)
}

// vncAuthResponse encrypts the 16-byte challenge with the VNC password using DES
// in ECB mode. VNC reverses the bit order of each key byte; the password is
// truncated or zero-padded to the 8-byte DES key length.
func vncAuthResponse(password string, challenge []byte) ([]byte, error) {
	key := make([]byte, 8)
	copy(key, password)
	for i := range key {
		key[i] = reverseBits(key[i])
	}
	block, err := des.NewCipher(key) //nolint:gosec // DES is mandated by the VNC auth scheme.
	if err != nil {
		return nil, fmt.Errorf("vnc des key: %w", err)
	}
	out := make([]byte, 16)
	block.Encrypt(out[0:8], challenge[0:8])
	block.Encrypt(out[8:16], challenge[8:16])
	return out, nil
}

func reverseBits(b byte) byte {
	var r byte
	for range 8 {
		r = (r << 1) | (b & 1)
		b >>= 1
	}
	return r
}
