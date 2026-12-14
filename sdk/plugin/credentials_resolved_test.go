package plugin

import (
	"strings"
	"testing"
)

func TestConnectConfigCredentialHelpersUseResolvedCredentials(t *testing.T) {
	cfg := ConnectConfig{Credentials: NewResolvedCredentials(
		CredentialBinding{Field: CredentialRefField, Credential: ResolvedCredential{
			ID:     "cred-default",
			Kind:   CredentialKindAPIToken,
			Values: map[string]string{"token": "secret", "subject": "identity"},
		}},
		CredentialBinding{Field: "api_credential", Credential: ResolvedCredential{
			ID:     "cred-field",
			Kind:   CredentialKindBearerToken,
			Values: map[string]string{"token": "field-secret", "subject": "field-identity"},
		}},
	)}
	if got := cfg.CredentialValueFor(CredentialRefField, "token"); got != "secret" {
		t.Fatalf("default credential token = %q", got)
	}
	if got := cfg.CredentialValueFor(CredentialRefField, "subject"); got != "identity" {
		t.Fatalf("default credential subject = %q", got)
	}
	if got := cfg.CredentialKindFor(CredentialRefField); got != CredentialKindAPIToken {
		t.Fatalf("default credential kind = %q", got)
	}
	if got := cfg.CredentialValueFor("api_credential", "token"); got != "field-secret" {
		t.Fatalf("field credential token = %q", got)
	}
	if got := cfg.CredentialValueFor("api_credential", "subject"); got != "field-identity" {
		t.Fatalf("field credential subject = %q", got)
	}
	if got := cfg.CredentialKindFor("api_credential"); got != CredentialKindBearerToken {
		t.Fatalf("field credential kind = %q", got)
	}

	cred, err := cfg.RequiredCredentialFor("api_credential", CredentialKindBearerToken)
	if err != nil {
		t.Fatalf("required credential: %v", err)
	}
	if cred.ID != "cred-field" {
		t.Fatalf("credential id = %q", cred.ID)
	}
}

func TestAMultipleCredentialFieldResolvesEveryCredentialInOrder(t *testing.T) {
	login := func(id string) CredentialBinding {
		return CredentialBinding{Field: "logins", Credential: ResolvedCredential{ID: id, Kind: CredentialKindContainerRegistry}}
	}
	cfg := ConnectConfig{Credentials: NewResolvedCredentials(login("a"), login("b"))}
	all := cfg.CredentialsFor("logins")
	if len(all) != 2 || all[0].ID != "a" || all[1].ID != "b" {
		t.Fatalf("CredentialsFor = %+v, want a then b", all)
	}
	if first, _ := cfg.CredentialFor("logins"); first.ID != "a" {
		t.Fatalf("CredentialFor = %q, want the first", first.ID)
	}
	if len(cfg.CredentialsFor("missing")) != 0 {
		t.Fatal("an unbound field resolves nothing")
	}
}

func TestCredentialIDsReadsOneIdOrAList(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want []string
		ok   bool
	}{
		{nil, nil, true},
		{"a", []string{"a"}, true},
		{[]any{"a", " b ", "", "a"}, []string{"a", "b"}, true},
		{[]string{"c"}, []string{"c"}, true},
		{[]any{"a", 1}, nil, false},
		{42, nil, false},
	} {
		got, ok := CredentialIDs(tc.in)
		if ok != tc.ok || strings.Join(got, ",") != strings.Join(tc.want, ",") {
			t.Fatalf("CredentialIDs(%#v) = %v, %v; want %v, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
	multi := Schema{Groups: []Group{{Name: "R", Fields: []Field{{
		Key: "logins", Label: "Logins", Type: FieldCredentialRef,
		Credential: &CredentialSelector{Kind: CredentialKindContainerRegistry, Multiple: true},
	}}}}}
	if err := multi.ValidateValues(map[string]any{"logins": []any{"a", "b"}}, nil); err != nil {
		t.Fatalf("a list on a Multiple field: %v", err)
	}
	if err := multi.ValidateValues(map[string]any{"logins": map[string]any{}}, nil); err == nil {
		t.Fatal("an object on a Multiple field must be refused")
	}
}
