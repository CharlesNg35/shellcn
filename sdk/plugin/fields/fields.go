// Package fields builds the connection-form fields many plugins share: the
// TLS group, authentication conditions, stored-credential pickers and the
// safety toggles and limits. Each builder returns a plain plugin.Field or
// plugin.Condition, so a plugin adjusts a label or help text by setting it on
// the result.
package fields

import (
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Keys of the shared fields; the plugin reads them back from ConnectConfig.
const (
	TLSMode       = "tls_mode"
	CACertificate = "ca_certificate"
	ReadOnly      = "read_only"
	Auth          = "auth"
)

// Equals holds while key's value is value.
func Equals(key string, value any) *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: key, Op: plugin.OpEq, Value: value}}}
}

// TLSEnabled holds for every TLS mode but disable.
func TLSEnabled() *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: TLSMode, Op: plugin.OpNeq, Value: plugin.TLSDisable}}}
}

// TLSVerified holds for the modes that verify the server certificate.
func TLSVerified() *plugin.Condition {
	return &plugin.Condition{AnyOf: []plugin.Rule{
		{Field: TLSMode, Op: plugin.OpEq, Value: plugin.TLSVerifyCA},
		{Field: TLSMode, Op: plugin.OpEq, Value: plugin.TLSVerifyFull},
	}}
}

// TLSModeSelect is the required TLS mode select, disabled by default.
func TLSModeSelect() plugin.Field {
	return TLSModeSelectDefault(plugin.TLSDisable)
}

// TLSModeSelectDefault is TLSModeSelect defaulting to mode, for a service
// reached only over TLS (verify-full for a hosted API).
func TLSModeSelectDefault(mode string) plugin.Field {
	return plugin.Field{
		Key: TLSMode, Label: "TLS mode", Type: plugin.FieldSelect, Required: true, Default: mode,
		Options: []plugin.Option{
			{Label: "Disable", Value: plugin.TLSDisable},
			{Label: "Require encryption", Value: plugin.TLSRequire},
			{Label: "Verify CA", Value: plugin.TLSVerifyCA},
			{Label: "Verify full", Value: plugin.TLSVerifyFull},
		},
	}
}

// CACertificateField is the PEM CA bundle, shown for the verifying modes.
func CACertificateField() plugin.Field {
	return plugin.Field{
		Key: CACertificate, Label: "CA certificate", Type: plugin.FieldTextarea, Secret: true,
		VisibleWhen: TLSVerified(), Help: "PEM CA bundle used for verify-ca and verify-full.",
	}
}

// ClientCertificateField picks a stored TLS client certificate for protocol,
// shown while TLS is on.
func ClientCertificateField(key, protocol string) plugin.Field {
	return plugin.Field{
		Key: key, Label: "Client certificate", Type: plugin.FieldCredentialRef,
		Credential:  &plugin.CredentialSelector{Kind: plugin.CredentialKindTLSClientCert, Protocols: []string{protocol}},
		VisibleWhen: TLSEnabled(), Help: "Optional stored client certificate and private key.",
	}
}

// TLSGroup is the "TLS" group: mode, CA certificate and, unless
// clientCertKey is blank, the client certificate picker.
func TLSGroup(clientCertKey, protocol string) plugin.Group {
	return TLSGroupDefault(clientCertKey, protocol, plugin.TLSDisable)
}

// TLSGroupDefault is TLSGroup with the mode defaulting to mode; read it back
// with TLSSettingsDefault and the same mode.
func TLSGroupDefault(clientCertKey, protocol, mode string) plugin.Group {
	group := plugin.Group{Name: "TLS", Fields: []plugin.Field{TLSModeSelectDefault(mode), CACertificateField()}}
	if clientCertKey != "" {
		group.Fields = append(group.Fields, ClientCertificateField(clientCertKey, protocol))
	}
	return group
}

// TLSSettings reads the fields of TLSGroup back; the client certificate is
// resolved by the caller from its credential.
func TLSSettings(cfg plugin.ConnectConfig, host, clientCertificate string) plugin.TLSSettings {
	return TLSSettingsDefault(cfg, host, clientCertificate, plugin.TLSDisable)
}

// TLSSettingsDefault is TLSSettings reading an unset mode as mode, the
// default TLSGroupDefault declared, so a connection saved before the field
// existed gets the same mode as a new one.
func TLSSettingsDefault(cfg plugin.ConnectConfig, host, clientCertificate, mode string) plugin.TLSSettings {
	return plugin.TLSSettings{
		Mode: cfg.StringOr(TLSMode, mode), Host: host,
		CACertificate: cfg.String(CACertificate), ClientCertificate: clientCertificate,
	}
}

// InlineAuth holds while the "auth" select is mode and none of the
// credential pickers holds a stored credential, for inline secret fields.
func InlineAuth(mode string, credentialKeys ...string) *plugin.Condition {
	rules := []plugin.Rule{{Field: Auth, Op: plugin.OpEq, Value: mode}}
	for _, key := range credentialKeys {
		rules = append(rules, plugin.Rule{Field: key, Op: plugin.OpEmpty})
	}
	return &plugin.Condition{AllOf: rules}
}

// StoredAuth holds while the "auth" select is mode or a credential is already
// picked in credentialKey, so a picked credential stays visible.
func StoredAuth(mode, credentialKey string) *plugin.Condition {
	return &plugin.Condition{AnyOf: []plugin.Rule{
		{Field: Auth, Op: plugin.OpEq, Value: mode},
		{Field: credentialKey, Op: plugin.OpNotEmpty},
	}}
}

// StoredCredential is a required picker for a stored credential of kind,
// scoped to protocol.
func StoredCredential(key, label string, kind plugin.CredentialKind, protocol string) plugin.Field {
	return plugin.Field{
		Key: key, Label: label, Type: plugin.FieldCredentialRef, Required: true,
		Credential: &plugin.CredentialSelector{Kind: kind, Protocols: []string{protocol}},
	}
}

// ReadOnlyToggle is the read-only toggle, on by default; help says what it
// blocks. Write routes check it with plugin.CheckWritable.
func ReadOnlyToggle(help string) plugin.Field {
	return plugin.Field{Key: ReadOnly, Label: "Read-only mode", Type: plugin.FieldToggle, Default: true, Help: help}
}

// Timeout is a duration field defaulting to def, read with ConnectConfig.Duration.
func Timeout(key, label string, def time.Duration) plugin.Field {
	return plugin.Field{Key: key, Label: label, Type: plugin.FieldDuration, Default: def.String()}
}

// Limit is a number field bounded to 1..high, read with ConnectConfig.IntIn.
func Limit(key, label string, def, high int) plugin.Field {
	return plugin.Field{
		Key: key, Label: label, Type: plugin.FieldNumber, Default: def,
		Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: high}},
	}
}
