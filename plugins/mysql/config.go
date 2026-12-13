package mysql

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/dbcred"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/fields"
)

const (
	defaultPort       = 3306
	defaultRowLimit   = 500
	defaultTimeout    = 30 * time.Second
	cancelGracePeriod = 5 * time.Second
	defaultMaxConns   = 4
	protocolName      = "mysql"
	credentialIDField = "credential_id"
	clientCertField   = "client_cert_id"
	authPassword      = "password"
	authCredential    = "credential"
)

type options struct {
	Host              string
	Port              int
	Database          string
	Username          string
	Password          string
	TLSMode           string
	CACertificate     string
	ClientCertificate string
	ReadOnly          bool
	RequireConfirm    bool
	QueryTimeout      time.Duration
	RowLimit          int
	MaxConns          int
	MaskedColumns     plugin.ColumnMask
}

func configSchema() plugin.Schema {
	passwordAuth := fields.InlineAuth(authPassword, credentialIDField)
	credentialAuth := fields.StoredAuth(authCredential, credentialIDField)
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Server", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true, Placeholder: "mysql.example.internal"},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Required: true, Default: defaultPort, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
			{Key: "database", Label: "Default database", Type: plugin.FieldText, Required: true, Default: "mysql"},
		}},
		{Name: "Authentication", Fields: []plugin.Field{
			{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: authPassword, Options: []plugin.Option{
				{Label: "Password", Value: authPassword},
				{Label: "Stored password", Value: authCredential},
			}},
			{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true, Placeholder: "root", VisibleWhen: passwordAuth},
			{Key: credentialIDField, Label: "Stored password", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: plugin.CredentialKindDBPassword, Protocols: []string{protocolName},
			}, VisibleWhen: credentialAuth, Help: "Reusable database password. The stored username can also supply the username."},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Secret: true, VisibleWhen: passwordAuth},
		}},
		fields.TLSGroup(clientCertField, protocolName),
		{Name: "Safety", Fields: []plugin.Field{
			fields.ReadOnlyToggle("Blocks INSERT, UPDATE, DELETE, DDL, TRUNCATE, OPTIMIZE, GRANT, and other write statements."),
			{Key: "require_destructive_confirmation", Label: "Confirm destructive statements", Type: plugin.FieldToggle, Default: true, Help: "Requires explicit confirmation before write, DDL, and privileged statements execute."},
			fields.Timeout("query_timeout", "Query timeout", defaultTimeout),
			fields.Limit("row_limit", "Row limit", defaultRowLimit, plugin.MaxPageLimit),
			fields.Limit("max_connections", "Pool size", defaultMaxConns, 20),
			{Key: "redact_columns", Label: "Redacted columns", Type: plugin.FieldTextarea, Help: "Comma or newline separated regular expressions for result columns that must be masked; empty masks the usual secret names, and @secret-keys keeps them alongside your own."},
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
	database := strings.TrimSpace(cfg.String("database"))
	if database == "" {
		return options{}, fmt.Errorf("%w: database is required", plugin.ErrInvalidInput)
	}
	auth := dbcred.ApplyPasswordCredential(cfg, cfg.String("username"), cfg.String("password"))
	if auth.Username == "" {
		return options{}, fmt.Errorf("%w: username is required", plugin.ErrInvalidInput)
	}
	tlsMode := cfg.StringOr("tls_mode", "disable")
	clientCertificate := dbcred.ApplyClientCertificateCredential(cfg, clientCertField, "", tlsMode, "").ClientCertificate
	rowLimit := cfg.IntIn("row_limit", defaultRowLimit, 1, plugin.MaxPageLimit)
	maxConns := cfg.IntIn("max_connections", defaultMaxConns, 1, 20)
	masked, err := plugin.ParseColumnMask(cfg.String("redact_columns"))
	if err != nil {
		return options{}, err
	}
	return options{
		Host:              host,
		Port:              port,
		Database:          database,
		Username:          auth.Username,
		Password:          auth.Password,
		TLSMode:           tlsMode,
		CACertificate:     cfg.String("ca_certificate"),
		ClientCertificate: clientCertificate,
		ReadOnly:          cfg.BoolOr("read_only", true),
		RequireConfirm:    cfg.BoolOr("require_destructive_confirmation", true),
		QueryTimeout:      cfg.Duration("query_timeout", defaultTimeout),
		RowLimit:          rowLimit,
		MaxConns:          maxConns,
		MaskedColumns:     masked,
	}, nil
}

func driverConfig(opts options, netTransport plugin.NetTransport) (*mysqldriver.Config, error) {
	cfg := mysqldriver.NewConfig()
	cfg.User = opts.Username
	cfg.Passwd = opts.Password
	cfg.Net = "tcp"
	cfg.Addr = net.JoinHostPort(opts.Host, strconv.Itoa(opts.Port))
	cfg.DBName = opts.Database
	// Dates and times stay MySQL's own text, so a DATE is never shifted into a
	// UTC instant and zero dates survive.
	cfg.ParseTime = false
	cfg.MultiStatements = false
	cfg.AllowNativePasswords = true
	cfg.CheckConnLiveness = true
	cfg.Timeout = opts.QueryTimeout
	cfg.ReadTimeout = opts.QueryTimeout
	cfg.WriteTimeout = opts.QueryTimeout
	cfg.Collation = "utf8mb4_unicode_ci"
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return netTransport.DialContext(ctx, network, addr)
	}
	tlsConfig, err := plugin.TLSSettings{
		Mode:              opts.TLSMode,
		Host:              opts.Host,
		CACertificate:     opts.CACertificate,
		ClientCertificate: opts.ClientCertificate,
	}.Config()
	if err != nil {
		return nil, err
	}
	cfg.TLS = tlsConfig
	return cfg, nil
}
