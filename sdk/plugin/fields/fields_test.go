package fields

import (
	"errors"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestTLSGroupShowsEachFieldForItsModes(t *testing.T) {
	group := TLSGroup("tls_client_cert", "acme")
	if len(group.Fields) != 3 || group.Name != "TLS" {
		t.Fatalf("TLSGroup = %+v", group)
	}
	ca, client := group.Fields[1], group.Fields[2]
	cases := []struct {
		mode             string
		showCA, showCert bool
	}{
		{plugin.TLSDisable, false, false},
		{plugin.TLSRequire, false, true},
		{plugin.TLSVerifyCA, true, true},
		{plugin.TLSVerifyFull, true, true},
	}
	for _, tc := range cases {
		values := map[string]any{TLSMode: tc.mode}
		if ca.VisibleWhen.Matches(values) != tc.showCA || client.VisibleWhen.Matches(values) != tc.showCert {
			t.Errorf("mode %s: CA shown %v, client cert shown %v", tc.mode, ca.VisibleWhen.Matches(values), client.VisibleWhen.Matches(values))
		}
	}
	if got := TLSGroup("", "acme"); len(got.Fields) != 2 {
		t.Errorf("without a client cert key the group has %d fields", len(got.Fields))
	}
	if client.Credential == nil || client.Credential.Kind != plugin.CredentialKindTLSClientCert || client.Credential.Protocols[0] != "acme" {
		t.Errorf("client certificate picker = %+v", client.Credential)
	}
}

func TestTLSSettingsReadsTheGroupBack(t *testing.T) {
	cfg := plugin.ConnectConfig{Config: map[string]any{TLSMode: " verify-full ", CACertificate: "PEM"}}
	got := TLSSettings(cfg, "db.internal", "CERT")
	want := plugin.TLSSettings{Mode: plugin.TLSVerifyFull, Host: "db.internal", CACertificate: "PEM", ClientCertificate: "CERT"}
	if got != want {
		t.Fatalf("TLSSettings = %+v", got)
	}
	if TLSSettings(plugin.ConnectConfig{}, "h", "").Mode != plugin.TLSDisable {
		t.Error("an unset mode must read as disabled")
	}
}

func TestTLSGroupDefaultMatchesItsReader(t *testing.T) {
	group := TLSGroupDefault("", "api", plugin.TLSVerifyFull)
	if group.Fields[0].Default != plugin.TLSVerifyFull {
		t.Fatalf("mode default = %v", group.Fields[0].Default)
	}
	if got := TLSSettingsDefault(plugin.ConnectConfig{}, "api.example", "", plugin.TLSVerifyFull).Mode; got != plugin.TLSVerifyFull {
		t.Fatalf("unset mode read as %q", got)
	}
	cfg := plugin.ConnectConfig{Config: map[string]any{TLSMode: plugin.TLSRequire}}
	if got := TLSSettingsDefault(cfg, "h", "", plugin.TLSVerifyFull).Mode; got != plugin.TLSRequire {
		t.Fatalf("a chosen mode must win, got %q", got)
	}
}

func TestAuthConditions(t *testing.T) {
	inline := InlineAuth("password", "credential_id", "auth_cert")
	stored := StoredAuth("credential", "credential_id")
	cases := []struct {
		values         map[string]any
		inline, stored bool
	}{
		{map[string]any{Auth: "password"}, true, false},
		{map[string]any{Auth: "password", "credential_id": "c1"}, false, true},
		{map[string]any{Auth: "password", "auth_cert": "c2"}, false, false},
		{map[string]any{Auth: "credential"}, false, true},
	}
	for _, tc := range cases {
		if inline.Matches(tc.values) != tc.inline || stored.Matches(tc.values) != tc.stored {
			t.Errorf("%v: inline %v stored %v", tc.values, inline.Matches(tc.values), stored.Matches(tc.values))
		}
	}
	if !Equals("tier", 2).Matches(map[string]any{"tier": "2"}) {
		t.Error("Equals compares loosely like every condition")
	}
}

func TestSafetyFieldsValidate(t *testing.T) {
	schema := plugin.Schema{Groups: []plugin.Group{{Name: "Safety", Fields: []plugin.Field{
		ReadOnlyToggle("Blocks writes."),
		Timeout("timeout", "Request timeout", 30*time.Second),
		Limit("row_limit", "Row limit", 100, plugin.MaxPageLimit),
		StoredCredential("credential_id", "Stored password", plugin.CredentialKindDBPassword, "acme"),
	}}}}
	if f := schema.Groups[0].Fields; f[0].Default != true || f[1].Default != "30s" || f[2].Default != 100 || !f[3].Required {
		t.Fatalf("defaults = %+v", f)
	}
	if err := schema.ValidateValues(map[string]any{"row_limit": 100, "credential_id": "c"}, nil); err != nil {
		t.Fatalf("valid values rejected: %v", err)
	}
	err := schema.ValidateValues(map[string]any{"row_limit": plugin.MaxPageLimit + 1, "credential_id": "c"}, nil)
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a row limit above the cap = %v, want invalid input", err)
	}
}
