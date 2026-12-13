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
	Host       string
	Port       int
	User       string
	Auth       string
	Password   string
	PrivateKey string
	Passphrase string
	HostKey    string
}

// Connect opens one SSH client for either the SSH or SFTP plugin.
func Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	opts, err := parseConnectOptions(cfg)
	if err != nil {
		return nil, err
	}
	auth, err := authMethods(opts)
	if err != nil {
		return nil, err
	}
	pin, err := parseHostKeyPin(opts.HostKey)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	changed := &hostKeyChangedError{expected: pin.fingerprint}
	sets := pin.algorithmSets()
	if known := rememberedHostKey(ctx, cfg.Storage, pin); known != nil {
		sets = withPreferredFamily(sets, known)
	}
	for _, algorithms := range sets {
		var matched ssh.PublicKey
		clientConfig := &ssh.ClientConfig{
			User:              opts.User,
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
		client, err := dialSSH(ctx, cfg.Net, addr, clientConfig)
		if err == nil {
			rememberHostKey(ctx, cfg.Storage, pin, matched)
			sess := NewSession(client)
			// Redialing reuses the stored auth and the pinned host key without
			// asking anyone, which holds only for non-interactive auth (password,
			// key). Keyboard-interactive or OTP auth would have to refuse redial.
			redialConfig := *clientConfig
			redialConfig.HostKeyCallback = func(_ string, _ net.Addr, presented ssh.PublicKey) error {
				return pin.check(presented)
			}
			sess.redial = func(ctx context.Context) (*ssh.Client, error) {
				ctx, cancel := context.WithTimeout(ctx, redialConfig.Timeout)
				defer cancel()
				return dialSSH(ctx, cfg.Net, addr, &redialConfig)
			}
			return sess, nil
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
			return nil, err
		}
	}
	return nil, changed
}

// dialSSH opens one connection and completes the handshake and auth.
func dialSSH(ctx context.Context, dialer plugin.NetTransport, addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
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

func parseConnectOptions(cfg plugin.ConnectConfig) (connectOptions, error) {
	port, ok := cfg.Int("port")
	if !ok || port == 0 {
		port = defaultPort
	}
	user := strings.TrimSpace(cfg.String("user"))
	if user == "" {
		user = strings.TrimSpace(cfg.String("username"))
	}
	opts := connectOptions{
		Host:       strings.TrimSpace(cfg.String("host")),
		Port:       port,
		User:       user,
		Auth:       strings.TrimSpace(cfg.String("auth")),
		Password:   cfg.String("password"),
		PrivateKey: cfg.String("private_key"),
		Passphrase: cfg.String("passphrase"),
		HostKey:    strings.TrimSpace(cfg.String("host_key")),
	}
	if opts.Auth == "" {
		opts.Auth = "password"
	}
	if opts.Host == "" {
		return connectOptions{}, fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return connectOptions{}, fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	if opts.HostKey == "" {
		return connectOptions{}, fmt.Errorf("%w: the server's host key must be pinned; fetch and trust it in the connection settings", plugin.ErrInvalidInput)
	}
	switch opts.Auth {
	case "stored_password":
		cred, err := cfg.RequiredCredentialFor(CredentialPasswordField, CredentialKindSSHPassword)
		if err != nil {
			return connectOptions{}, err
		}
		user, err := cred.RequiredValue("username")
		if err != nil {
			return connectOptions{}, err
		}
		opts.User = strings.TrimSpace(user)
		opts.Password, err = cred.RequiredValue("password")
		if err != nil {
			return connectOptions{}, err
		}
	case "stored_private_key":
		cred, err := cfg.RequiredCredentialFor(CredentialPrivateKeyField, CredentialKindSSHPrivateKey)
		if err != nil {
			return connectOptions{}, err
		}
		user, err := cred.RequiredValue("username")
		if err != nil {
			return connectOptions{}, err
		}
		opts.User = strings.TrimSpace(user)
		opts.PrivateKey, err = cred.RequiredValue("private_key")
		if err != nil {
			return connectOptions{}, err
		}
		opts.Passphrase = cred.Value("passphrase")
	}
	if opts.User == "" {
		return connectOptions{}, fmt.Errorf("%w: user is required", plugin.ErrInvalidInput)
	}
	return opts, nil
}

func authMethods(opts connectOptions) ([]ssh.AuthMethod, error) {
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
		return nil, fmt.Errorf("%w: parse private key: %v", plugin.ErrInvalidInput, err)
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
}
