package redis

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/plugins/shared/dbcred"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/fields"
)

const (
	protocolName      = "redis"
	defaultPort       = 6379
	defaultTimeout    = 5 * time.Second
	defaultPoolSize   = 8
	maxPoolSize       = 50
	defaultScanCount  = 200
	defaultValueLimit = 500
	credentialIDField = "credential_id"
	clientCertField   = "client_cert_id"
	authNone          = "none"
	authPassword      = "password"
	authCredential    = "credential"
)

type options struct {
	Host              string
	Port              int
	Database          int
	Username          string
	Password          string
	TLSMode           string
	CACertificate     string
	ClientCertificate string
	ReadOnly          bool
	RequireConfirm    bool
	Timeout           time.Duration
	PoolSize          int
	ScanCount         int
	ValueLimit        int
	KeyPattern        string
}

func configSchema() plugin.Schema {
	passwordAuth := fields.InlineAuth(authPassword, credentialIDField)
	credentialAuth := fields.StoredAuth(authCredential, credentialIDField)
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Server", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true, Placeholder: "redis.example.internal"},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Required: true, Default: defaultPort, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
		}},
		{Name: "Authentication", Fields: []plugin.Field{
			{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: authNone, Options: []plugin.Option{
				{Label: "None", Value: authNone},
				{Label: "Password", Value: authPassword},
				{Label: "Stored password", Value: authCredential},
			}},
			{Key: "username", Label: "Username", Type: plugin.FieldText, Placeholder: "default", VisibleWhen: passwordAuth},
			{Key: credentialIDField, Label: "Stored password", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: plugin.CredentialKindDBPassword, Protocols: []string{protocolName},
			}, VisibleWhen: credentialAuth, Help: "Reusable Redis password. The stored username can also supply the ACL username."},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Secret: true, VisibleWhen: passwordAuth},
		}},
		fields.TLSGroup(clientCertField, protocolName),
		{Name: "Safety", Fields: []plugin.Field{
			fields.ReadOnlyToggle("Blocks writes and deletes from the key browser and terminal when enabled."),
			{Key: "require_write_confirmation", Label: "Confirm write commands", Type: plugin.FieldToggle, Default: true, Help: "Requires confirmation before write, delete, and administrative Redis commands execute from the command console."},
			fields.Timeout("timeout", "Command timeout", defaultTimeout),
			fields.Limit("pool_size", "Pool size", defaultPoolSize, maxPoolSize),
			{Key: "scan_count", Label: "Scan count", Type: plugin.FieldNumber, Default: defaultScanCount, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 10}, {Type: plugin.ValidatorMax, Value: plugin.MaxPageLimit}}},
			fields.Limit("value_limit", "Collection read limit", defaultValueLimit, plugin.MaxPageLimit),
			{Key: "key_pattern", Label: "Key pattern", Type: plugin.FieldText, Default: "*", Help: "Default SCAN pattern for the key browser."},
		}},
	}}
}

func parseOptions(cfg plugin.ConnectConfig) (options, error) {
	host := strings.TrimSpace(cfg.String("host"))
	if host == "" {
		return options{}, fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	port, ok := cfg.Int("port")
	if !ok || port == 0 {
		port = defaultPort
	}
	if port < 1 || port > 65535 {
		return options{}, fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	auth := dbcred.AuthMaterial{}
	switch strings.TrimSpace(cfg.String("auth")) {
	case "", authNone:
	case authPassword, authCredential:
		auth = dbcred.ApplyPasswordCredential(cfg, cfg.String("username"), cfg.String("password"))
	default:
		return options{}, fmt.Errorf("%w: unsupported authentication method", plugin.ErrInvalidInput)
	}
	tlsMode := cfg.StringOr("tls_mode", "disable")
	scanCount := cfg.IntIn("scan_count", defaultScanCount, 1, plugin.MaxPageLimit)
	valueLimit := cfg.IntIn("value_limit", defaultValueLimit, 1, plugin.MaxPageLimit)
	pattern := strings.TrimSpace(cfg.String("key_pattern"))
	if pattern == "" {
		pattern = "*"
	}
	return options{
		Host:              host,
		Port:              port,
		Database:          0,
		Username:          auth.Username,
		Password:          auth.Password,
		TLSMode:           tlsMode,
		CACertificate:     cfg.String("ca_certificate"),
		ClientCertificate: dbcred.ApplyClientCertificateCredential(cfg, clientCertField, "", tlsMode, "").ClientCertificate,
		ReadOnly:          cfg.BoolOr("read_only", true),
		RequireConfirm:    cfg.BoolOr("require_write_confirmation", true),
		Timeout:           cfg.Duration("timeout", defaultTimeout),
		PoolSize:          cfg.IntIn("pool_size", defaultPoolSize, 1, maxPoolSize),
		ScanCount:         scanCount,
		ValueLimit:        valueLimit,
		KeyPattern:        pattern,
	}, nil
}

func clientOptions(opts options, netTransport plugin.NetTransport) (*redisclient.Options, error) {
	tlsConfig, err := plugin.TLSSettings{Mode: opts.TLSMode, Host: opts.Host, CACertificate: opts.CACertificate, ClientCertificate: opts.ClientCertificate}.Config()
	if err != nil {
		return nil, err
	}
	return &redisclient.Options{
		Addr:         net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port)),
		Username:     opts.Username,
		Password:     opts.Password,
		DB:           opts.Database,
		PoolSize:     opts.PoolSize,
		DialTimeout:  opts.Timeout,
		ReadTimeout:  opts.Timeout,
		WriteTimeout: opts.Timeout,
		TLSConfig:    tlsConfig,
		Dialer: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return netTransport.DialContext(ctx, network, addr)
		},
	}, nil
}
