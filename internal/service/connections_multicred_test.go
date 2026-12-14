package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/pluginregistry"
	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/internal/transport"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type registryLoginsPlugin struct{}

func (registryLoginsPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "engine", Version: "0", Title: "Engine",
		Category: plugin.CategoryContainers, Layout: plugin.LayoutTabs,
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Config: plugin.Schema{Groups: []plugin.Group{{Name: "Registries", Fields: []plugin.Field{{
			Key: "registry_logins", Label: "Registry logins", Type: plugin.FieldCredentialRef,
			Credential: &plugin.CredentialSelector{Kind: plugin.CredentialKindContainerRegistry, Multiple: true},
		}}}}},
		Tabs: []plugin.Panel{{Key: "main", Label: "Main", Type: plugin.PanelTable}},
	}
}

func (registryLoginsPlugin) Routes() []plugin.Route { return nil }
func (registryLoginsPlugin) Connect(context.Context, plugin.ConnectConfig) (plugin.Session, error) {
	return nil, nil
}

type multiCredFixture struct {
	st    *store.Store
	reg   *pluginregistry.Registry
	creds *service.CredentialService
	conns *service.ConnectionService
	vault secrets.SecretStore
}

func newMultiCredFixture(t *testing.T) multiCredFixture {
	t.Helper()
	key, _ := secrets.GenerateMasterKey()
	vault, err := secrets.NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewMemory()
	reg := pluginregistry.New()
	reg.MustRegister(registryLoginsPlugin{})
	creds := service.NewCredentialService(st.Credentials, st.CredentialGrants, vault, service.WithCredentialKindCatalog(reg))
	return multiCredFixture{st: st, reg: reg, creds: creds, conns: service.NewConnectionService(st.Connections, reg, creds, vault), vault: vault}
}

func (f multiCredFixture) login(t *testing.T, owner, registry string) string {
	t.Helper()
	cred, err := f.creds.Create(context.Background(), service.NewCredentialInput{
		OwnerID: owner, Name: registry, Kind: string(plugin.CredentialKindContainerRegistry),
		Values: map[string]string{"registry": registry, "username": "ci", "password": "pw-" + registry},
	})
	if err != nil {
		t.Fatalf("create %s login: %v", registry, err)
	}
	return cred.ID
}

func TestAConnectionCarriesSeveralRegistryLoginsToThePlugin(t *testing.T) {
	ctx := context.Background()
	f := newMultiCredFixture(t)
	hub, ghcr := f.login(t, "u1", "docker.io"), f.login(t, "u1", "ghcr.io")
	conn, err := f.conns.Create(ctx, "u1", service.ConnectionInput{
		Name: "engine", Protocol: "engine", Transport: string(plugin.TransportDirect),
		Config: map[string]any{"registry_logins": []any{hub, ghcr}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	cfg, _, err := service.NewConnector(f.reg, f.creds, f.vault, transport.NewRegistry()).Build(ctx, models.User{ID: "u1"}, conn)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	var got []string
	for _, c := range cfg.CredentialsFor("registry_logins") {
		got = append(got, c.Values["registry"]+"="+c.Values["password"])
	}
	if !slices.Equal(got, []string{"docker.io=pw-docker.io", "ghcr.io=pw-ghcr.io"}) {
		t.Fatalf("resolved logins = %v", got)
	}
	if used, _ := f.conns.ReferencesCredential(ctx, ghcr); !used {
		t.Fatal("a login held in a list must count as referenced")
	}

	stranger := f.login(t, "u2", "quay.io")
	if _, err := f.conns.Create(ctx, "u1", service.ConnectionInput{
		Name: "engine", Protocol: "engine", Transport: string(plugin.TransportDirect),
		Config: map[string]any{"registry_logins": []any{hub, stranger}},
	}); err == nil {
		t.Fatal("a login the owner may not use must be refused")
	}
}

func TestAnEditorKeepsTheRegistryLoginsTheyCannotSee(t *testing.T) {
	ctx := context.Background()
	f := newMultiCredFixture(t)
	shared, private := f.login(t, "u1", "docker.io"), f.login(t, "u1", "ghcr.io")
	_ = f.st.CredentialGrants.Create(ctx, &models.CredentialGrant{ID: "g1", CredentialID: shared, SubjectID: "u2", Access: models.AccessView})
	conn, err := f.conns.Create(ctx, "u1", service.ConnectionInput{
		Name: "engine", Protocol: "engine", Transport: string(plugin.TransportDirect),
		Config: map[string]any{"registry_logins": []any{shared, private}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	detail := f.conns.Detail(ctx, "u2", conn)
	state := detail.Credentials["registry_logins"]
	if ids, _ := plugin.CredentialIDs(detail.Config["registry_logins"]); !slices.Equal(ids, []string{shared}) {
		t.Fatalf("editor sees ids %v, want only the shared login", ids)
	}
	if state.Hidden != 1 || len(state.Summaries) != 1 || state.Summaries[0].ID != shared || state.Readable {
		t.Fatalf("state = %+v, want one readable summary and one hidden login", state)
	}

	own := f.login(t, "u2", "quay.io")
	updated, err := f.conns.Update(ctx, conn, service.ConnectionInput{
		Name: "engine", Transport: string(plugin.TransportDirect), ActorID: "u2",
		Config:              map[string]any{"registry_logins": []any{own}},
		PreserveCredentials: []string{"registry_logins"},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if ids, _ := plugin.CredentialIDs(updated.Config["registry_logins"]); !slices.Equal(ids, []string{own, private}) {
		t.Fatalf("stored logins = %v, want the editor's own plus the hidden one (the shared one was removed)", ids)
	}

	updated, err = f.conns.Update(ctx, updated, service.ConnectionInput{
		Name: "engine", Transport: string(plugin.TransportDirect), ActorID: "u2",
		Config: map[string]any{"registry_logins": []any{own}},
	})
	if err != nil {
		t.Fatalf("update without preserve: %v", err)
	}
	if ids, _ := plugin.CredentialIDs(updated.Config["registry_logins"]); !slices.Equal(ids, []string{own}) {
		t.Fatalf("stored logins = %v, want only what the editor submitted", ids)
	}
}

func TestACopyKeepsOnlyTheRegistryLoginsItsOwnerMayUse(t *testing.T) {
	ctx := context.Background()
	f := newMultiCredFixture(t)
	shared, private := f.login(t, "u1", "docker.io"), f.login(t, "u1", "ghcr.io")
	_ = f.st.CredentialGrants.Create(ctx, &models.CredentialGrant{ID: "g1", CredentialID: shared, SubjectID: "u2", Access: models.AccessView})
	conn, err := f.conns.Create(ctx, "u1", service.ConnectionInput{
		Name: "engine", Protocol: "engine", Transport: string(plugin.TransportDirect),
		Config: map[string]any{"registry_logins": []any{shared, private}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	dup, err := f.conns.Duplicate(ctx, "u2", conn)
	if err != nil {
		t.Fatalf("duplicate: %v", err)
	}
	if ids, _ := plugin.CredentialIDs(dup.Config["registry_logins"]); !slices.Equal(ids, []string{shared}) {
		t.Fatalf("copied logins = %v, want only the one shared with the new owner", ids)
	}
}

func TestAMalformedLoginListIsRefusedEvenWithHiddenLogins(t *testing.T) {
	ctx := context.Background()
	f := newMultiCredFixture(t)
	shared, private := f.login(t, "u1", "docker.io"), f.login(t, "u1", "ghcr.io")
	_ = f.st.CredentialGrants.Create(ctx, &models.CredentialGrant{ID: "g1", CredentialID: shared, SubjectID: "u2", Access: models.AccessView})
	conn, err := f.conns.Create(ctx, "u1", service.ConnectionInput{
		Name: "engine", Protocol: "engine", Transport: string(plugin.TransportDirect),
		Config: map[string]any{"registry_logins": []any{shared, private}},
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	for _, bad := range []any{42, []any{shared, 7}, map[string]any{"id": shared}} {
		_, err := f.conns.Update(ctx, conn, service.ConnectionInput{
			Name: "engine", Transport: string(plugin.TransportDirect), ActorID: "u2",
			Config:              map[string]any{"registry_logins": bad},
			PreserveCredentials: []string{"registry_logins"},
		})
		if !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("update with %v = %v, want it refused", bad, err)
		}
	}
	stored, _ := f.st.Connections.Get(ctx, conn.ID)
	if ids, _ := plugin.CredentialIDs(stored.Config["registry_logins"]); !slices.Equal(ids, []string{shared, private}) {
		t.Fatalf("stored logins = %v, want them untouched", ids)
	}
}

func TestARegistryLoginRefusesAUserNameInTheHost(t *testing.T) {
	f := newMultiCredFixture(t)
	_, err := f.creds.Create(context.Background(), service.NewCredentialInput{
		OwnerID: "u1", Name: "leaky", Kind: string(plugin.CredentialKindContainerRegistry),
		Values: map[string]string{"registry": "bob:hunter2@ghcr.io", "username": "bob", "password": "hunter2"},
	})
	if !errors.Is(err, plugin.ErrInvalidInput) || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("create = %v, want a refusal that does not echo the password", err)
	}
	_, err = f.creds.Create(context.Background(), service.NewCredentialInput{
		OwnerID: "u1", Name: "fullwidth", Kind: string(plugin.CredentialKindContainerRegistry),
		Values: map[string]string{"registry": "bob:hunter2\uff20ghcr.io", "username": "bob", "password": "hunter2"},
	})
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("create with a fullwidth @ = %v, want it refused", err)
	}
}

func TestALegacyRegistryWithAPasswordInItIsNeverShown(t *testing.T) {
	ctx := context.Background()
	f := newMultiCredFixture(t)
	id := f.login(t, "u1", "ghcr.io")
	legacy, _ := f.st.Credentials.Get(ctx, id)
	legacy.Values["registry"] = "bob:hunter2@ghcr.io"
	if err := f.st.Credentials.Update(ctx, &legacy); err != nil {
		t.Fatal(err)
	}
	_ = f.st.CredentialGrants.Create(ctx, &models.CredentialGrant{ID: "g1", CredentialID: id, SubjectID: "u2", Access: models.AccessView})

	summary, ok := f.creds.SummaryIfUsable(ctx, "u2", id)
	if !ok {
		t.Fatal("the grantee cannot see the shared login")
	}
	listed, err := f.creds.ListUsable(ctx, "u2", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range append(listed, summary) {
		if strings.Contains(fmt.Sprint(s.Values), "hunter2") {
			t.Fatalf("a grantee sees %v", s.Values)
		}
		if s.Values["username"] != "ci" {
			t.Fatalf("the valid public values went too: %v", s.Values)
		}
	}
}
