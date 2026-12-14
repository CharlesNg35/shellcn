package dockerengine

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func loginBinding(registry, user, pass string) plugin.CredentialBinding {
	return plugin.CredentialBinding{Field: RegistryLoginsField, Credential: plugin.ResolvedCredential{
		Kind:   plugin.CredentialKindContainerRegistry,
		Values: map[string]string{"registry": registry, "username": user, "password": pass},
	}}
}

func TestRegistryLoginsAreKeyedByTheHostImagesName(t *testing.T) {
	cfg := plugin.ConnectConfig{Credentials: plugin.NewResolvedCredentials(
		loginBinding("https://GHCR.io/", "octo", "p1"),
		loginBinding("index.docker.io", "hubber", "p2"),
		loginBinding("registry.local:5000/team", "ci", "p3"),
		loginBinding("ghcr.io", "second", "ignored"),
		loginBinding(" ", "nobody", "x"),
		loginBinding("https://bob:pw@Harbor.corp/v2", "bob", "p4"),
	)}
	s := &Session{logins: registryLogins(cfg)}
	var got []string
	for _, l := range s.logins {
		got = append(got, l.registry+"="+l.username)
	}
	if strings.Join(got, ",") != "ghcr.io=octo,docker.io=hubber,registry.local:5000=ci,harbor.corp=bob" {
		t.Fatalf("logins = %v", got)
	}
	for ref, want := range map[string]string{
		"alpine:3.20":       "hubber",
		"library/nginx":     "hubber",
		"ghcr.io/org/app:1": "octo",
		"registry.local:5000/team/api@sha256:" + strings.Repeat("a", 64): "ci",
		"quay.io/org/x":   "",
		"not a reference": "",
	} {
		login, _ := s.loginFor(ref)
		if login.username != want {
			t.Errorf("loginFor(%q) = %q, want %q", ref, login.username, want)
		}
	}
}

func decodeAuth(t *testing.T, header string) map[string]any {
	t.Helper()
	if header == "" {
		return nil
	}
	raw, err := base64.URLEncoding.DecodeString(header)
	if err != nil {
		t.Fatalf("auth header: %v", err)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestPullsSignInWithTheLoginOfTheImagesRegistryOnly(t *testing.T) {
	var auths []map[string]any
	pull := func(w http.ResponseWriter, r *http.Request) {
		auths = append(auths, decodeAuth(t, r.Header.Get("X-Registry-Auth")))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "Digest: sha256:1"})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /images/create": pull})
	s.logins = []registryLogin{{registry: "ghcr.io", username: "octo", password: "secret"}}

	rec := &frameRecorder{ctx: context.Background()}
	if err := PullImageStream(rcFor(s, map[string]string{"image": "ghcr.io/org/app:1"}), rec); err != nil {
		t.Fatal(err)
	}
	if err := s.pullImage(context.Background(), "alpine:3.20"); err != nil {
		t.Fatal(err)
	}
	if len(auths) != 2 || auths[0]["username"] != "octo" || auths[0]["password"] != "secret" {
		t.Fatalf("ghcr pull auth = %v", auths)
	}
	if auths[1]["username"] != nil {
		t.Fatalf("a Docker Hub pull must not carry the ghcr login, got %v", auths[1])
	}
}

func TestARefusedPullPointsAtTheRegistryLoginsSetting(t *testing.T) {
	denied := func(w http.ResponseWriter, _ *http.Request) {
		msg := "pull access denied for corp/private, repository does not exist or may require 'docker login'"
		_ = json.NewEncoder(w).Encode(map[string]any{"errorDetail": map[string]any{"message": msg}, "error": msg})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /images/create": denied})
	rec := &frameRecorder{ctx: context.Background()}
	if err := PullImageStream(rcFor(s, map[string]string{"image": "corp/private:1"}), rec); err != nil {
		t.Fatal(err)
	}
	last := rec.frames[len(rec.frames)-1]
	if msg, _ := last["error"].(string); last["status"] != "failed" || !strings.Contains(msg, "add a login for docker.io under Registry logins") {
		t.Fatalf("refused pull frame = %+v", last)
	}
	if err := s.pullImage(context.Background(), "corp/private:1"); err == nil || !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "Registry logins") {
		t.Fatalf("refused pull error = %v", err)
	}

	s.logins = []registryLogin{{registry: "docker.io", username: "hubber", password: "wrong"}}
	rec = &frameRecorder{ctx: context.Background()}
	_ = PullImageStream(rcFor(s, map[string]string{"image": "corp/private:1"}), rec)
	if msg, _ := rec.frames[len(rec.frames)-1]["error"].(string); strings.Contains(msg, "Registry logins") {
		t.Fatalf("with a login configured the hint misleads: %q", msg)
	}
}

func TestCheckingARegistryLoginSignsTheDaemonIn(t *testing.T) {
	var sent map[string]any
	auth := func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&sent)
		if sent["password"] != "secret" {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "incorrect username or password"})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Status": "Login Succeeded"})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /auth": auth})
	s.logins = []registryLogin{
		{registry: "ghcr.io", username: "octo", password: "secret"},
		{registry: "docker.io", username: "hubber", password: "wrong"},
	}

	if _, err := CheckRegistry(rcFor(s, map[string]string{"id": "ghcr.io"})); err != nil {
		t.Fatalf("good login: %v", err)
	}
	if sent["serveraddress"] != "ghcr.io" || sent["username"] != "octo" {
		t.Fatalf("login sent %v", sent)
	}
	sent = nil
	_, err := CheckRegistry(rcFor(s, map[string]string{"id": "docker.io"}))
	if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), "docker.io refused the login for hubber") {
		t.Fatalf("bad login: %v", err)
	}
	if sent["serveraddress"] != nil && sent["serveraddress"] != "" {
		t.Fatalf("Docker Hub signs in at the daemon's default address, sent %v", sent["serveraddress"])
	}
	if _, err := CheckRegistry(rcFor(s, map[string]string{"id": "quay.io"})); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("unknown registry: %v", err)
	}

	page, err := ListRegistries(rcFor(s, nil))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := json.Marshal(page)
	if strings.Contains(string(body), "secret") || strings.Contains(string(body), "wrong") || !strings.Contains(string(body), `"username":"octo"`) {
		t.Fatalf("registry list = %s", body)
	}
}

func TestPushesUseAStoredLoginOnlyWhenTheConnectionAllowsIt(t *testing.T) {
	var auths []map[string]any
	push := func(w http.ResponseWriter, r *http.Request) {
		auth := decodeAuth(t, r.Header.Get("X-Registry-Auth"))
		auths = append(auths, auth)
		if auth == nil {
			msg := "unauthorized: authentication required"
			_ = json.NewEncoder(w).Encode(map[string]any{"errorDetail": map[string]any{"message": msg}, "error": msg})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "Pushed"})
	}
	_, s := newCountingDaemon(t, map[string]any{"POST /images/ghcr.io/org/app/push": push})
	s.logins = []registryLogin{{registry: "ghcr.io", username: "octo", password: "secret"}}
	pushAs := func(body string) error {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, s, map[string]string{"id": "ghcr.io/org/app:1"}, nil, []byte(body))
		_, err := PushImage(rc)
		return err
	}

	err := pushAs(`{}`)
	if auths[0] != nil {
		t.Fatalf("a push sent the stored login while pushes with stored logins are off: %v", auths[0])
	}
	if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), `turn on "Allow pushes with stored registry logins"`) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("refused push error = %v, want a pointer to the setting", err)
	}

	if err := pushAs(`{"username":"me","password":"typed"}`); err != nil || auths[1]["username"] != "me" {
		t.Fatalf("typed push = %v, auth %v", err, auths[1])
	}

	s.pushLogins = true
	if err := pushAs(`{}`); err != nil || auths[2]["username"] != "octo" || auths[2]["password"] != "secret" {
		t.Fatalf("allowed push = %v, auth %v", err, auths[2])
	}
}

func TestARegistryNamesExactlyOneHost(t *testing.T) {
	for raw, want := range map[string]string{
		"ghcr.io":                       "ghcr.io",
		"https://GHCR.io/":              "ghcr.io",
		"registry.local:5000/team":      "registry.local:5000",
		"[::1]:5000":                    "[::1]:5000",
		"index.docker.io":               "docker.io",
		"https://bob:pw@Harbor.corp/v2": "harbor.corp",
		"https://ghcr.io/v2/@evil.com":  "ghcr.io",
		"ghcr.io/org@docker.io":         "ghcr.io",
		"ghcr.io?x=@evil.com":           "ghcr.io",
		"ghcr.io#@evil.com":             "ghcr.io",
		`ghcr.io\@evil.com`:             "ghcr.io",
		"bob:pw@ghcr.io@evil.com":       "",
		"bob:p/ss@w0rd@harbor.corp":     "",
		"bob＠evil.com":                  "evil.com",
		"ghcr.io／x@evil.com":            "ghcr.io",
		"not a host":                    "",
		"":                              "",
	} {
		if got := normalizeRegistry(raw); got != want {
			t.Errorf("normalizeRegistry(%q) = %q, want %q", raw, got, want)
		}
	}
}
