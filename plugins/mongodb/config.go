package mongodb

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/charlesng35/shellcn/plugins/shared/dbcred"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/fields"
)

const (
	protocolName      = "mongodb"
	defaultPort       = 27017
	defaultTimeout    = 10 * time.Second
	defaultPoolSize   = 8
	maxPoolSize       = 50
	defaultDocLimit   = 500
	credentialIDField = "credential_id"
	authCertField     = "auth_client_cert_id"
	clientCertField   = "client_cert_id"
	authPassword      = "password"
	authCredential    = "credential"
	authClientCert    = "client_certificate"
)

type optionsData struct {
	Host              string
	Port              int
	Database          string
	AuthSource        string
	AuthMechanism     string
	Username          string
	Password          string
	TLSMode           string
	CACertificate     string
	ClientCertificate string
	ReadOnly          bool
	RequireConfirm    bool
	Timeout           time.Duration
	PoolSize          int
	DocumentLimit     int
}

func configSchema() plugin.Schema {
	passwordAuth := fields.InlineAuth(authPassword, credentialIDField, authCertField)
	usernameAuth := plugin.Condition{AnyOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: authPassword}, {Field: "auth", Op: plugin.OpEq, Value: authClientCert}, {Field: authCertField, Op: plugin.OpNotEmpty}}}
	credentialAuth := fields.StoredAuth(authCredential, credentialIDField)
	passwordMechanismAuth := plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpNeq, Value: authClientCert}, {Field: authCertField, Op: plugin.OpEmpty}}}
	optionalClientCertificate := plugin.Condition{AllOf: []plugin.Rule{{Field: "tls_mode", Op: plugin.OpNeq, Value: "disable"}, {Field: "auth", Op: plugin.OpNeq, Value: authClientCert}}}
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Server", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true, Placeholder: "mongodb.example.internal"},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Required: true, Default: defaultPort, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
			{Key: "database", Label: "Default database", Type: plugin.FieldText, Required: true, Default: "admin"},
		}},
		{Name: "Authentication", Fields: []plugin.Field{
			{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: authPassword, Options: []plugin.Option{
				{Label: "Password", Value: authPassword},
				{Label: "Stored password", Value: authCredential},
				{Label: "Client certificate", Value: authClientCert},
			}},
			{Key: "username", Label: "Username", Type: plugin.FieldText, VisibleWhen: &usernameAuth},
			{Key: credentialIDField, Label: "Stored password", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: plugin.CredentialKindDBPassword, Protocols: []string{protocolName},
			}, VisibleWhen: credentialAuth, Help: "Reusable MongoDB password. The stored username can also supply the username."},
			{Key: authCertField, Label: "Client certificate", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: plugin.CredentialKindTLSClientCert, Protocols: []string{protocolName},
			}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: authClientCert}}}, Help: "Reusable X.509 client certificate and private key."},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Secret: true, VisibleWhen: passwordAuth},
			{Key: "auth_source", Label: "Auth source", Type: plugin.FieldText, Default: "admin", VisibleWhen: &passwordMechanismAuth},
			{Key: "auth_mechanism", Label: "Auth mechanism", Type: plugin.FieldSelect, VisibleWhen: &passwordMechanismAuth, Options: []plugin.Option{
				{Label: "Default", Value: ""},
				{Label: "SCRAM-SHA-256", Value: "SCRAM-SHA-256"},
				{Label: "SCRAM-SHA-1", Value: "SCRAM-SHA-1"},
				{Label: "PLAIN", Value: "PLAIN"},
			}},
		}},
		{Name: "TLS", Fields: []plugin.Field{
			fields.TLSModeSelect(),
			fields.CACertificateField(),
			{Key: clientCertField, Label: "Client certificate", Type: plugin.FieldCredentialRef, Credential: &plugin.CredentialSelector{
				Kind: plugin.CredentialKindTLSClientCert, Protocols: []string{protocolName},
			}, VisibleWhen: &optionalClientCertificate, Help: "Optional PEM containing the client certificate and private key for mTLS when password authentication is used."},
		}},
		{Name: "Safety", Fields: []plugin.Field{
			fields.ReadOnlyToggle("Blocks inserts, updates, deletes, collection drops, and write commands."),
			{Key: "require_write_confirmation", Label: "Confirm write commands", Type: plugin.FieldToggle, Default: true, Help: "Requires confirmation before write and administrative MongoDB commands execute from the console."},
			fields.Timeout("timeout", "Command timeout", defaultTimeout),
			fields.Limit("pool_size", "Pool size", defaultPoolSize, maxPoolSize),
			fields.Limit("document_limit", "Document limit", defaultDocLimit, plugin.MaxPageLimit),
		}},
	}}
}

func parseOptions(cfg plugin.ConnectConfig) (optionsData, error) {
	host := strings.TrimSpace(cfg.String("host"))
	if host == "" {
		return optionsData{}, fmt.Errorf("%w: host is required", plugin.ErrInvalidInput)
	}
	port, ok := cfg.Int("port")
	if !ok || port == 0 {
		port = defaultPort
	}
	if port < 1 || port > 65535 {
		return optionsData{}, fmt.Errorf("%w: port must be between 1 and 65535", plugin.ErrInvalidInput)
	}
	database := strings.TrimSpace(cfg.String("database"))
	if database == "" {
		database = "admin"
	}
	tlsMode := cfg.StringOr("tls_mode", "disable")
	auth := dbcred.ApplyPasswordCredential(cfg, cfg.String("username"), cfg.String("password"))
	clientCertificate := dbcred.ApplyClientCertificateCredential(cfg, clientCertField, "", tlsMode, "").ClientCertificate
	authMechanism := strings.TrimSpace(cfg.String("auth_mechanism"))
	authSource := cfg.StringOr("auth_source", "admin")
	certAuthMode := cfg.String("auth") == authClientCert || cfg.CredentialValueFor(authCertField, "certificate") != ""
	if certAuthMode {
		certAuth := dbcred.ApplyClientCertificateCredential(cfg, authCertField, cfg.String("username"), tlsMode, "")
		auth.Username = certAuth.Username
		auth.Password = ""
		tlsMode = certAuth.TLSMode
		clientCertificate = certAuth.ClientCertificate
		authMechanism = "MONGODB-X509"
		authSource = "$external"
	}
	if certAuthMode && clientCertificate == "" {
		return optionsData{}, fmt.Errorf("%w: client certificate is required", plugin.ErrInvalidInput)
	}
	limit := cfg.IntIn("document_limit", defaultDocLimit, 1, plugin.MaxPageLimit)
	return optionsData{
		Host:              host,
		Port:              port,
		Database:          database,
		AuthSource:        authSource,
		AuthMechanism:     authMechanism,
		Username:          auth.Username,
		Password:          auth.Password,
		TLSMode:           tlsMode,
		CACertificate:     cfg.String("ca_certificate"),
		ClientCertificate: clientCertificate,
		ReadOnly:          cfg.BoolOr("read_only", true),
		RequireConfirm:    cfg.BoolOr("require_write_confirmation", true),
		Timeout:           cfg.Duration("timeout", defaultTimeout),
		PoolSize:          cfg.IntIn("pool_size", defaultPoolSize, 1, maxPoolSize),
		DocumentLimit:     limit,
	}, nil
}

func clientOptions(opts optionsData, netTransport plugin.NetTransport) (*options.ClientOptions, error) {
	tlsConfig, err := plugin.TLSSettings{Mode: opts.TLSMode, Host: opts.Host, CACertificate: opts.CACertificate, ClientCertificate: opts.ClientCertificate}.Config()
	if err != nil {
		return nil, err
	}
	co := options.Client().
		ApplyURI("mongodb://" + net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))).
		SetAppName("ShellCN").
		SetConnectTimeout(opts.Timeout).
		SetServerSelectionTimeout(opts.Timeout).
		SetTimeout(opts.Timeout).
		SetMaxPoolSize(uint64(opts.PoolSize)).
		SetDialer(contextDialer{net: netTransport})
	if tlsConfig != nil {
		co.SetTLSConfig(tlsConfig)
	}
	if opts.Username != "" || opts.Password != "" || opts.AuthMechanism == "MONGODB-X509" {
		co.SetAuth(options.Credential{
			AuthMechanism: opts.AuthMechanism,
			AuthSource:    opts.AuthSource,
			Username:      opts.Username,
			Password:      opts.Password,
			PasswordSet:   opts.Password != "",
		})
	}
	return co, nil
}

type contextDialer struct {
	net plugin.NetTransport
}

func (d contextDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return d.net.DialContext(ctx, network, address)
}
