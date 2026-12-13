// Package ftps implements the FTP over TLS filesystem plugin.
package ftps

import (
	"context"
	"fmt"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/plugins/shared/ftpfs"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const protocolName = "ftps"

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:          plugin.CurrentAPIVersion,
		Name:                protocolName,
		Version:             "0.1.0",
		Title:               "FTPS",
		Description:         "File browser for FTP servers secured with TLS.",
		Icon:                plugin.Lucide("folder-lock"),
		Category:            plugin.CategoryFiles,
		Config:              configSchema(),
		Capabilities:        []plugin.Capability{"filesystem"},
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Layout:              plugin.LayoutSingle,
		Streams:             filesystem.Streams(protocolName),
		Tabs: []plugin.Panel{filesystem.FilesTab(
			protocolName,
			filesystem.WithMove(protocolName),
			filesystem.WithCopy(protocolName),
			filesystem.WithArchive(protocolName),
			filesystem.WithDetails(protocolName),
		)},
	}
}

func (p *Plugin) Routes() []plugin.Route {
	return filesystem.Routes(protocolName, protocolName)
}

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	mode := ftpfs.TLSMode(cfg.String("tls_mode"))
	if mode == "" {
		mode = ftpfs.TLSExplicit
	}
	if mode != ftpfs.TLSExplicit && mode != ftpfs.TLSImplicit {
		return nil, fmt.Errorf("%w: unsupported tls mode %q", plugin.ErrInvalidInput, mode)
	}
	return ftpfs.Connect(ctx, cfg, ftpfs.Options{TLSMode: mode, VerifyTLS: true})
}

func configSchema() plugin.Schema {
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Server", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true, Placeholder: "files.example.com"},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Default: ftpfs.DefaultFTPPort, Help: "Explicit TLS usually uses 21; implicit TLS usually uses 990.", Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
			{Key: "root_path", Label: "Root path", Type: plugin.FieldText, Default: "/", Placeholder: "/"},
			{Key: "passive_port_start", Label: "Passive port start", Type: plugin.FieldNumber, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}, Help: "Optional. Data connections to a lower port are refused, so the server cannot send the gateway to other ports."},
			{Key: "passive_port_end", Label: "Passive port end", Type: plugin.FieldNumber, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}, Help: "Optional. Data connections to a higher port are refused."},
			{Key: "epsv", Label: "Extended passive mode (EPSV)", Type: plugin.FieldToggle, Default: true, Help: "Turn off for servers or NAT devices that answer EPSV wrongly; PASV is used instead. Active mode is not offered: the server would have to connect back to the gateway."},
			{Key: "tls_mode", Label: "TLS mode", Type: plugin.FieldSelect, Required: true, Default: string(ftpfs.TLSExplicit), Options: []plugin.Option{
				{Label: "Explicit TLS", Value: string(ftpfs.TLSExplicit)},
				{Label: "Implicit TLS", Value: string(ftpfs.TLSImplicit)},
			}},
			{Key: "verify_tls", Label: "Verify TLS certificate", Type: plugin.FieldToggle, Default: true},
		}},
		{Name: "Authentication", Fields: authFields()},
	}}
}

func authFields() []plugin.Field {
	return []plugin.Field{
		{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: "password", Options: []plugin.Option{
			{Label: "Username & password", Value: "password"},
			{Label: "Stored FTPS credential", Value: "credential"},
			{Label: "Anonymous FTP", Value: "anonymous"},
		}},
		{Key: "username", Label: "Username", Type: plugin.FieldText, Required: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}}}},
		{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true, Secret: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}}}},
		{Key: "credential_id", Label: "FTPS credential", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
			Kind: plugin.CredentialKindBasicAuth, Protocols: []string{protocolName},
		}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "credential"}}}},
	}
}
