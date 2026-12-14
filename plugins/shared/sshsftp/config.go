// Package sshsftp contains the shared SSH session and SFTP route implementation.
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
	defaultPort = 22

	CredentialPasswordField   = "credential_password_id"
	CredentialPrivateKeyField = "credential_private_key_id"
)

type connectOptions struct {
	credentials
	Host    string
	Port    int
	HostKey string
	Jump    *jumpOptions
	Alive   keepalive
}

// credentials is one resolved login: the target's, or the jump host's.
type credentials struct {
	User       string
	Auth       string
	Password   string
	PrivateKey string
	Passphrase string
}

// Connect opens one SSH client for either the SSH or SFTP plugin, through the
// jump host when one is configured.
func Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	opts, err := parseConnectOptions(cfg)
	if err != nil {
		return nil, err
	}
	auth, err := authMethods(opts.credentials)
	if err != nil {
		return nil, err
	}
	dialer := cfg.Net
	var hop *jumpHop
	if opts.Jump != nil {
		if hop, err = newJumpHop(cfg, opts.Jump); err != nil {
			return nil, err
		}
		dialer = hop
	}
	addr := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	client, redialConfig, err := dialPinned(ctx, cfg.Storage, dialer, addr, opts.User, auth, hostKeyField, opts.HostKey)
	if err != nil {
		if hop != nil {
			_ = hop.Close()
		}
		return nil, err
	}
	sess := NewSession(client)
	sess.jump = hop
	sess.alive = opts.Alive
	sess.storage = cfg.Storage
	sess.watch(sess.primary)
	if hop != nil {
		hop.startWatching(sess.watch)
	}
	// Redialing reuses the stored auth and the pinned host key without asking
	// anyone, which holds only for non-interactive auth (password, key).
	// Keyboard-interactive or OTP auth would have to refuse redial.
	sess.redial = func(ctx context.Context) (*ssh.Client, error) {
		ctx, cancel := context.WithTimeout(ctx, redialConfig.config.Timeout)
		defer cancel()
		return dialSSH(ctx, dialer, addr, redialConfig.config)
	}
	return sess, nil
}

// pinnedDial is what dialPinned settled on: the config that redials the same
// host with a pin-only host key check.
type pinnedDial struct {
	config *ssh.ClientConfig
}

// dialPinned authenticates to addr, accepting only the host key pinned in the
// config field named field. A fingerprint pin is tried one key family at a
// time, so a server holding several keys still matches the pinned one. An
// empty pin stops at the handshake with a trust challenge for the key the
// server presented, which the person reviews before it is pinned.
func dialPinned(ctx context.Context, storage plugin.Storage, dialer plugin.NetTransport, addr, user string, auth []ssh.AuthMethod, field, raw string) (*ssh.Client, pinnedDial, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, pinnedDial{}, firstSightChallenge(ctx, dialer, addr, field)
	}
	pin, err := parseHostKeyPinFor(field, raw)
	if err != nil {
		return nil, pinnedDial{}, err
	}
	changed := &hostKeyChangedError{expected: pin.fingerprint, field: field}
	sets := pin.algorithmSets()
	if known := rememberedHostKey(ctx, storage, pin); known != nil {
		sets = withPreferredFamily(sets, known)
	}
	for _, algorithms := range sets {
		var matched ssh.PublicKey
		config := &ssh.ClientConfig{
			User:              user,
			Auth:              auth,
			HostKeyAlgorithms: algorithms,
			HostKeyCallback: func(_ string, _ net.Addr, presented ssh.PublicKey) error {
				if err := pin.check(presented); err != nil {
					return err
				}
				matched = presented
				return nil
			},
			Timeout: 15 * time.Second,
		}
		client, err := dialSSH(ctx, dialer, addr, config)
		if err == nil {
			rememberHostKey(ctx, storage, pin, matched)
			redial := *config
			redial.HostKeyCallback = func(_ string, _ net.Addr, presented ssh.PublicKey) error {
				return pin.check(presented)
			}
			return client, pinnedDial{config: &redial}, nil
		}
		var mismatch *hostKeyChangedError
		switch {
		case errors.As(err, &mismatch):
			// The first family tried is the preferred one; later families
			// would replace its key with, say, the RSA key.
			if changed.got == "" {
				changed = mismatch
			}
		case !noCommonHostKeyAlgorithm(err):
			return nil, pinnedDial{}, err
		}
	}
	return nil, pinnedDial{}, changed
}

// dialSSH opens one connection and completes the handshake and auth.
func dialSSH(ctx context.Context, dialer plugin.NetTransport, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		// A jump host's own trust challenge or refusal reaches the person as is.
		var untrusted *plugin.UntrustedError
		if errors.As(err, &untrusted) || errors.Is(err, plugin.ErrUnavailable) || errors.Is(err, plugin.ErrUnauthorized) {
			return nil, err
		}
		return nil, fmt.Errorf("%w: dial ssh target: %w", plugin.ErrUnavailable, err)
	}
	cc, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		var mismatch *hostKeyChangedError
		if errors.As(err, &mismatch) {
			return nil, mismatch
		}
		return nil, plugin.LoginError("ssh handshake failed", err)
	}
	return ssh.NewClient(cc, chans, reqs), nil
}

// firstSightChallenge reads the key a host presents and asks for it to be
// trusted. Nothing is sent to the host beyond the handshake.
func firstSightChallenge(ctx context.Context, dialer plugin.NetTransport, addr, field string) error {
	keys, err := presentedHostKeys(ctx, dialer, addr)
	if err != nil {
		return err
	}
	fingerprint := ssh.FingerprintSHA256(keys[0])
	subject := "server"
	if field == jumpHostKeyField {
		subject = "jump host"
	}
	return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
		Field: field,
		Value: fingerprint,
		Kind:  "host key",
		Description: fmt.Sprintf("The %s presents this %s key for the first time. Compare it with the key on the %s (ssh-keygen -lf /etc/ssh/ssh_host_%s_key.pub) before trusting it.",
			subject, keys[0].Type(), subject, hostKeyFile(keys[0].Type())),
	}}
}

// credentialFields names the config keys one login is read from.
type credentialFields struct {
	auth, user, password, privateKey, passphrase, storedPassword, storedPrivateKey string
}

var targetCredentialFields = credentialFields{
	user: "user", password: "password", privateKey: "private_key", passphrase: "passphrase",
	storedPassword: CredentialPasswordField, storedPrivateKey: CredentialPrivateKeyField,
}

func parseConnectOptions(cfg plugin.ConnectConfig) (connectOptions, error) {
	port, ok := cfg.Int("port")
	if !ok || port == 0 {
		port = defaultPort
	}
	opts := connectOptions{
		Host:    strings.TrimSpace(cfg.String("host")),
		Port:    port,
		HostKey: strings.TrimSpace(cfg.String("host_key")),
	}
	if opts.Host == "" {
		return connectOptions{}, fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return connectOptions{}, fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	fields := targetCredentialFields
	fields.auth = strings.TrimSpace(cfg.String("auth"))
	if fields.auth == "" {
		fields.auth = "password"
	}
	creds, err := resolveCredentials(cfg, fields)
	if err != nil {
		return connectOptions{}, err
	}
	opts.credentials = creds
	if opts.Jump, err = parseJumpOptions(cfg, creds); err != nil {
		return connectOptions{}, err
	}
	// Behind a jump host the target's key may still be unpinned: the first
	// connect then asks for it to be trusted.
	if opts.HostKey == "" && opts.Jump == nil {
		return connectOptions{}, fmt.Errorf("%w: the server's host key must be pinned; fetch and trust it in the connection settings", plugin.ErrInvalidInput)
	}
	if opts.Alive, err = parseKeepalive(cfg); err != nil {
		return connectOptions{}, err
	}
	return opts, nil
}

// resolveCredentials reads one login from the config, from a stored
// credential when the auth method names one.
func resolveCredentials(cfg plugin.ConnectConfig, f credentialFields) (credentials, error) {
	c := credentials{Auth: f.auth}
	switch f.auth {
	case "password", "private_key":
		c.User = strings.TrimSpace(cfg.String(f.user))
		if c.User == "" && f.user == "user" {
			c.User = strings.TrimSpace(cfg.String("username"))
		}
		c.Password = cfg.String(f.password)
		c.PrivateKey = cfg.String(f.privateKey)
		c.Passphrase = cfg.String(f.passphrase)
	case "stored_password", "stored_private_key":
		field, kind := f.storedPassword, CredentialKindSSHPassword
		if f.auth == "stored_private_key" {
			field, kind = f.storedPrivateKey, CredentialKindSSHPrivateKey
		}
		cred, err := cfg.RequiredCredentialFor(field, kind)
		if err != nil {
			return credentials{}, err
		}
		user, err := cred.RequiredValue("username")
		if err != nil {
			return credentials{}, err
		}
		c.User = strings.TrimSpace(user)
		if f.auth == "stored_password" {
			if c.Password, err = cred.RequiredValue("password"); err != nil {
				return credentials{}, err
			}
		} else {
			if c.PrivateKey, err = cred.RequiredValue("private_key"); err != nil {
				return credentials{}, err
			}
			c.Passphrase = cred.Value("passphrase")
		}
	default:
		return credentials{}, fmt.Errorf("%w: unsupported auth method %q", plugin.ErrInvalidInput, f.auth)
	}
	if c.User == "" {
		return credentials{}, fmt.Errorf("%w: user is required", plugin.ErrInvalidInput)
	}
	return c, nil
}

func authMethods(opts credentials) ([]ssh.AuthMethod, error) {
	switch opts.Auth {
	case "password":
		if opts.Password == "" {
			return nil, fmt.Errorf("%w: password is required", plugin.ErrInvalidInput)
		}
		return []ssh.AuthMethod{ssh.Password(opts.Password)}, nil
	case "private_key":
		return privateKeyAuth(opts.PrivateKey, opts.Passphrase)
	case "stored_password":
		if opts.Password == "" {
			return nil, fmt.Errorf("%w: stored password credential is required", plugin.ErrInvalidInput)
		}
		return []ssh.AuthMethod{ssh.Password(opts.Password)}, nil
	case "stored_private_key":
		return privateKeyAuth(opts.PrivateKey, opts.Passphrase)
	default:
		return nil, fmt.Errorf("%w: unsupported auth method %q", plugin.ErrInvalidInput, opts.Auth)
	}
}

func privateKeyAuth(pem, passphrase string) ([]ssh.AuthMethod, error) {
	if strings.TrimSpace(pem) == "" {
		return nil, fmt.Errorf("%w: private key is required", plugin.ErrInvalidInput)
	}
	var (
		signer ssh.Signer
		err    error
	)
	if passphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(pem), []byte(passphrase))
	} else {
		signer, err = ssh.ParsePrivateKey([]byte(pem))
	}
	if err != nil {
		return nil, fmt.Errorf("%w: parse private key: %w", plugin.ErrInvalidInput, err)
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
}
