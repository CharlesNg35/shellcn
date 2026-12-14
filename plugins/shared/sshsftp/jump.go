package sshsftp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/crypto/ssh"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Jump host config keys. They sit at the top level of the connection config,
// so the direct transport's target allowlist admits the jump host and nothing
// more: the target itself is reached from the jump host, not the gateway.
const (
	jumpEnabledField          = "jump_enabled"
	jumpHostField             = "jump_host"
	jumpPortField             = "jump_port"
	jumpUserField             = "jump_user"
	jumpAuthField             = "jump_auth"
	jumpPasswordField         = "jump_password"
	jumpPrivateKeyField       = "jump_private_key"
	jumpPassphraseField       = "jump_passphrase"
	jumpHostKeyField          = "jump_host_key"
	jumpCredentialPassword    = "jump_credential_password_id"
	jumpCredentialPrivateKey  = "jump_credential_private_key_id"
	jumpAuthSameAsTarget      = "same"
	jumpAuthPassword          = "password"
	jumpAuthPrivateKey        = "private_key"
	jumpAuthStoredPassword    = "stored_password"
	jumpAuthStoredPrivateKey  = "stored_private_key"
	jumpHostKeyPlaceholderKey = "ssh-ed25519 AAAA… or SHA256:…"
)

func jumpEnabled(config map[string]any) bool {
	on, _ := config[jumpEnabledField].(bool)
	return on
}

// JumpHostGroup declares the optional jump host (ProxyJump): one SSH hop the
// gateway authenticates to, with its own pinned host key, before it reaches
// the target through it. protocol scopes the stored-credential pickers.
func JumpHostGroup(protocol string) plugin.Group {
	on := &plugin.Condition{AllOf: []plugin.Rule{{Field: jumpEnabledField, Op: plugin.OpEq, Value: true}}}
	authIs := func(auth string) *plugin.Condition {
		return &plugin.Condition{AllOf: []plugin.Rule{
			{Field: jumpEnabledField, Op: plugin.OpEq, Value: true},
			{Field: jumpAuthField, Op: plugin.OpEq, Value: auth},
		}}
	}
	ownUser := &plugin.Condition{AllOf: []plugin.Rule{{Field: jumpEnabledField, Op: plugin.OpEq, Value: true}}, AnyOf: []plugin.Rule{
		{Field: jumpAuthField, Op: plugin.OpEq, Value: jumpAuthPassword},
		{Field: jumpAuthField, Op: plugin.OpEq, Value: jumpAuthPrivateKey},
	}}
	return plugin.Group{Name: "Jump host", Fields: []plugin.Field{
		{
			Key: jumpEnabledField, Label: "Connect through a jump host", Type: plugin.FieldToggle, Default: false,
			Help: "Reach this server through a bastion, like ssh -J. The gateway connects to the jump host, then opens the server from there.",
		},
		{Key: jumpHostField, Label: "Jump host", Type: plugin.FieldText, Required: true, Placeholder: "bastion.example.com", VisibleWhen: on},
		{Key: jumpPortField, Label: "Jump port", Type: plugin.FieldNumber, Default: defaultPort, VisibleWhen: on, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
		{
			Key: jumpHostKeyField, Label: "Jump host key", Type: plugin.FieldTextarea, Required: true, Pin: true, VisibleWhen: on,
			Placeholder: jumpHostKeyPlaceholderKey,
			Help:        "The jump host's key is pinned like the server's, so a spoofed bastion is refused.",
			Probe: &plugin.FieldProbe{
				Label: "Fetch jump host key", ConfirmLabel: "Trust and pin",
				Requires: []string{jumpHostField}, Target: []string{jumpHostField, jumpPortField},
			},
		},
		{Key: jumpAuthField, Label: "Jump host authentication", Type: plugin.FieldSelect, Required: true, Default: jumpAuthSameAsTarget, VisibleWhen: on, Options: []plugin.Option{
			{Label: "Same as the server", Value: jumpAuthSameAsTarget},
			{Label: "Password", Value: jumpAuthPassword},
			{Label: "Private key", Value: jumpAuthPrivateKey},
			{Label: "Stored SSH password", Value: jumpAuthStoredPassword},
			{Label: "Stored SSH private key", Value: jumpAuthStoredPrivateKey},
		}},
		{Key: jumpUserField, Label: "Jump host username", Type: plugin.FieldText, Required: true, VisibleWhen: ownUser},
		{Key: jumpPasswordField, Label: "Jump host password", Type: plugin.FieldPassword, Required: true, Secret: true, VisibleWhen: authIs(jumpAuthPassword)},
		{Key: jumpPrivateKeyField, Label: "Jump host private key", Type: plugin.FieldTextarea, Required: true, Secret: true, Help: "PEM-encoded private key.", VisibleWhen: authIs(jumpAuthPrivateKey)},
		{Key: jumpPassphraseField, Label: "Jump host key passphrase", Type: plugin.FieldPassword, Secret: true, VisibleWhen: authIs(jumpAuthPrivateKey)},
		{Key: jumpCredentialPassword, Label: "Stored SSH password for the jump host", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
			Kind: CredentialKindSSHPassword, Protocols: []string{protocol},
		}, VisibleWhen: authIs(jumpAuthStoredPassword)},
		{Key: jumpCredentialPrivateKey, Label: "Stored SSH private key for the jump host", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
			Kind: CredentialKindSSHPrivateKey, Protocols: []string{protocol},
		}, VisibleWhen: authIs(jumpAuthStoredPrivateKey)},
	}}
}

type jumpOptions struct {
	Host    string
	Port    int
	HostKey string
	creds   credentials
}

// parseJumpOptions reads the jump host, or nil when none is configured.
// "Same as the server" reuses the target's resolved credentials.
func parseJumpOptions(cfg plugin.ConnectConfig, target credentials) (*jumpOptions, error) {
	if !jumpEnabled(cfg.Config) {
		return nil, nil
	}
	opts := &jumpOptions{
		Host:    strings.TrimSpace(cfg.String(jumpHostField)),
		HostKey: strings.TrimSpace(cfg.String(jumpHostKeyField)),
	}
	opts.Port, _ = cfg.Int(jumpPortField)
	if opts.Port == 0 {
		opts.Port = defaultPort
	}
	if opts.Host == "" {
		return nil, fmt.Errorf("%w: the jump host is required", plugin.ErrInvalidInput)
	}
	if opts.Port < 1 || opts.Port > 65535 {
		return nil, fmt.Errorf("%w: the jump port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	if opts.HostKey == "" {
		return nil, fmt.Errorf("%w: the jump host's key must be pinned; fetch and trust it in the connection settings", plugin.ErrInvalidInput)
	}
	auth := strings.TrimSpace(cfg.String(jumpAuthField))
	if auth == "" || auth == jumpAuthSameAsTarget {
		opts.creds = target
		return opts, nil
	}
	creds, err := resolveCredentials(cfg, credentialFields{
		auth: auth, user: jumpUserField, password: jumpPasswordField,
		privateKey: jumpPrivateKeyField, passphrase: jumpPassphraseField,
		storedPassword: jumpCredentialPassword, storedPrivateKey: jumpCredentialPrivateKey,
	})
	if err != nil {
		return nil, fmt.Errorf("jump host: %w", err)
	}
	opts.creds = creds
	return opts, nil
}

// jumpHop is the NetTransport the target is dialed through: every dial opens
// a direct-tcpip channel on one shared, pinned connection to the jump host,
// which is redialed when it drops.
type jumpHop struct {
	net     plugin.NetTransport
	addr    string
	user    string
	auth    []ssh.AuthMethod
	pin     string
	storage plugin.Storage
	// watch starts the session's keepalive on each new jump connection.
	watch func(*pooledClient)

	mu      sync.Mutex
	current *pooledClient
	closed  bool
}

func (j *jumpHop) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func (j *jumpHop) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		pc, err := j.connection(ctx)
		if err != nil {
			return nil, err
		}
		conn, err := pc.client.DialContext(ctx, network, addr)
		if err == nil {
			return conn, nil
		}
		var refused *ssh.OpenChannelError
		if errors.As(err, &refused) {
			return nil, fmt.Errorf("%w: the jump host refused to open %s (%s); check AllowTcpForwarding on the jump host", plugin.ErrUnavailable, addr, refused.Message)
		}
		if attempt > 0 || ctx.Err() != nil {
			return nil, fmt.Errorf("%w: reach %s through the jump host: %v", plugin.ErrUnavailable, addr, err) //nolint:errorlint // a dial cause such as a cancelled context must not reclassify an unreachable target
		}
		j.drop(pc)
	}
}

// connection returns the live jump connection, dialing it when there is none.
// Dials run under the lock, so concurrent opens share one.
func (j *jumpHop) connection(ctx context.Context) (*pooledClient, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed {
		return nil, errConnectionLost
	}
	if j.current != nil && j.current.alive() {
		return j.current, nil
	}
	client, _, err := dialPinned(ctx, j.storage, j.net, j.addr, j.user, j.auth, jumpHostKeyField, j.pin)
	if err != nil {
		var mismatch *hostKeyChangedError
		var untrusted *plugin.UntrustedError
		if errors.As(err, &mismatch) || errors.As(err, &untrusted) {
			return nil, err
		}
		return nil, fmt.Errorf("jump host %s: %w", j.addr, err)
	}
	j.current = newPooledClient(client)
	if j.watch != nil {
		j.watch(j.current)
	}
	return j.current, nil
}

func (j *jumpHop) drop(pc *pooledClient) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.current == pc {
		_ = pc.client.Close()
		j.current = nil
	}
}

func (j *jumpHop) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.closed = true
	if j.current == nil {
		return nil
	}
	err := j.current.client.Close()
	j.current = nil
	return err
}

func newJumpHop(cfg plugin.ConnectConfig, opts *jumpOptions) (*jumpHop, error) {
	auth, err := authMethods(opts.creds)
	if err != nil {
		return nil, fmt.Errorf("jump host: %w", err)
	}
	return &jumpHop{
		net:     cfg.Net,
		addr:    net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)),
		user:    opts.creds.User,
		auth:    auth,
		pin:     opts.HostKey,
		storage: cfg.Storage,
	}, nil
}

// startWatching hands the hop the session's keepalive, applied to the jump
// connection dialed before the session existed and to every later one.
func (j *jumpHop) startWatching(watch func(*pooledClient)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.watch = watch
	if j.current != nil {
		watch(j.current)
	}
}
