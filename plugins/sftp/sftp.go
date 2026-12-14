// Package sftp implements the file-only SFTP protocol plugin.
package sftp

import (
	"context"

	"github.com/charlesng35/shellcn/plugins/shared/sshsftp"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Plugin exposes file-only SFTP access over SSH.
type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:          plugin.CurrentAPIVersion,
		Name:                "sftp",
		Version:             "0.1.0",
		Title:               "SFTP",
		Description:         "File browser over SSH SFTP.",
		Icon:                plugin.Lucide("server"),
		Category:            plugin.CategoryFiles,
		Config:              configSchema(),
		Capabilities:        []plugin.Capability{"filesystem"},
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Layout:              plugin.LayoutSingle,
		Tabs:                []plugin.Panel{filesTab()},
	}
}

func (p *Plugin) Routes() []plugin.Route {
	return sshsftp.Routes("sftp", "sftp", false)
}

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return sshsftp.Connect(ctx, cfg)
}

// CheckConfig rejects an unusable host key pin when the connection is saved.
func (p *Plugin) CheckConfig(_ context.Context, config map[string]any) ([]plugin.FieldError, error) {
	return sshsftp.CheckHostKeyConfig(config), nil
}

// ProbeConfig fetches the server host key for trust-on-first-use pinning.
func (p *Plugin) ProbeConfig(ctx context.Context, req plugin.ProbeRequest) (plugin.ProbeResult, error) {
	return sshsftp.ProbeHostKey(ctx, req)
}

func configSchema() plugin.Schema {
	inlineAuth := plugin.Condition{AnyOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}, {Field: "auth", Op: plugin.OpEq, Value: "private_key"}}}
	return plugin.Schema{Groups: []plugin.Group{
		{Name: "Basic", Fields: []plugin.Field{
			{Key: "host", Label: "Host", Type: plugin.FieldText, Required: true, Placeholder: "10.0.0.1"},
			{Key: "port", Label: "Port", Type: plugin.FieldNumber, Default: 22, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
			{Key: "user", Label: "Username", Type: plugin.FieldText, Required: true, Default: "root", VisibleWhen: &inlineAuth},
			sshsftp.HostKeyField(),
		}},
		{Name: "Auth", Fields: []plugin.Field{
			{Key: "auth", Label: "Authentication", Type: plugin.FieldSelect, Required: true, Default: "password", Options: []plugin.Option{
				{Label: "Password", Value: "password"},
				{Label: "Private key", Value: "private_key"},
				{Label: "Stored SSH password", Value: "stored_password"},
				{Label: "Stored SSH private key", Value: "stored_private_key"},
			}},
			{Key: sshsftp.CredentialPasswordField, Label: "Stored SSH password", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: sshsftp.CredentialKindSSHPassword, Protocols: []string{"sftp"},
			}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "stored_password"}}}},
			{Key: sshsftp.CredentialPrivateKeyField, Label: "Stored SSH private key", Type: plugin.FieldCredentialRef, Required: true, Credential: &plugin.CredentialSelector{
				Kind: sshsftp.CredentialKindSSHPrivateKey, Protocols: []string{"sftp"},
			}, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "stored_private_key"}}}},
			{Key: "password", Label: "Password", Type: plugin.FieldPassword, Required: true, Secret: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "password"}}}},
			{Key: "private_key", Label: "Private key", Type: plugin.FieldTextarea, Required: true, Secret: true, Help: "PEM-encoded private key.", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "private_key"}}}},
			{Key: "passphrase", Label: "Key passphrase", Type: plugin.FieldPassword, Secret: true, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "auth", Op: plugin.OpEq, Value: "private_key"}}}},
		}},
		sshsftp.JumpHostGroup("sftp"),
		sshsftp.ConnectionGroup(),
	}}
}

func filesTab() plugin.Panel {
	return plugin.Panel{
		Key: "files", Label: "Files", Icon: plugin.Lucide("folder"),
		Type:   plugin.PanelFileBrowser,
		Source: &plugin.DataSource{RouteID: "sftp.sftp.list", Params: map[string]string{"path": "."}},
		Config: plugin.FileBrowserConfig{
			PathParam: "path",
			Routes: plugin.FileBrowserRoutes{
				Read:     "sftp.sftp.read",
				Download: "sftp.sftp.download",
				Write:    "sftp.sftp.write",
				Mkdir:    "sftp.sftp.mkdir",
				Rename:   "sftp.sftp.rename",
				Delete:   "sftp.sftp.delete",
				Move:     "sftp.sftp.move",
				Copy:     "sftp.sftp.copy",
				Chmod:    "sftp.sftp.chmod",
				Chown:    "sftp.sftp.chown",
				Archive:  "sftp.sftp.archive",
				Search:   "sftp.sftp.search",
				Details:  "sftp.sftp.details",
			},
			Upload: plugin.FileUploadConfig{
				RouteID:   "sftp.sftp.upload",
				FieldName: "files",
				Multiple:  true,
				MaxBytes:  plugin.MaxUploadBytes,
				KeepBoth:  plugin.KeepBothExclusive,
			},
			Writable: true,
		},
	}
}
