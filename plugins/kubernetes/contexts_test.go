package kubernetes

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const eksContext = "arn:aws:eks:eu-west-1:1:cluster/stage"

const twoContextKubeconfig = `apiVersion: v1
kind: Config
clusters:
- name: prod
  cluster: {server: "https://prod.example:6443"}
- name: stage
  cluster: {server: "https://stage.example:6443"}
contexts:
- name: prod
  context: {cluster: prod, user: u}
- name: "` + eksContext + `"
  context: {cluster: stage, user: u}
current-context: prod
users:
- name: u
  user: {token: t}
`

// contextSession builds a root session as Connect does, without its health check.
func contextSession(t *testing.T, switching bool) *Session {
	t.Helper()
	contexts, current, err := kubeconfigContexts(twoContextKubeconfig, "")
	if err != nil {
		t.Fatal(err)
	}
	restCfg, err := kubeconfigRESTConfig(twoContextKubeconfig, "")
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{kubeconfig: twoContextKubeconfig, contextName: current, transport: plugin.TransportDirect}
	if switching {
		s.contexts = contexts
	}
	if err := s.wireClients(restCfg); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSwitchingContextReachesThatContextsCluster(t *testing.T) {
	s := contextSession(t, true)
	for _, name := range []string{"", "prod"} {
		if got, err := s.forContext(name); err != nil || got != s {
			t.Fatalf("forContext(%q) = %v, %v; want the root session", name, got, err)
		}
	}
	child, err := s.forContext(eksContext)
	if err != nil {
		t.Fatal(err)
	}
	if child.rest.Host != "https://stage.example:6443" || child.parent != s || child.contextName != eksContext {
		t.Fatalf("child session: host %q, parent %v, context %q", child.rest.Host, child.parent == s, child.contextName)
	}
	if again, _ := s.forContext(eksContext); again != child {
		t.Fatal("a second request built a second session for the same context")
	}
	_ = s.Close()
	if !child.stopped {
		t.Fatal("closing the connection left the context's session running")
	}
	if _, err := s.forContext(eksContext); !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("closed session served a context: %v", err)
	}
}

func TestContextSwitchingIsRefusedUnlessAllowed(t *testing.T) {
	off := contextSession(t, false)
	if _, err := off.forContext(eksContext); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("switching off: %v, want forbidden", err)
	}
	on := contextSession(t, true)
	if _, err := on.forContext("nowhere"); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown context: %v, want invalid input", err)
	}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, off, map[string]string{"context": eksContext}, nil, nil)
	if _, err := sess(rc); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("a request scoped to another context reached it with switching off: %v", err)
	}
}

func TestListContextsOffersOnlyOtherContexts(t *testing.T) {
	list := func(s *Session) []map[string]any {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, nil, nil, nil)
		page, err := ListContexts(rc)
		if err != nil {
			t.Fatal(err)
		}
		return page.(plugin.Page[map[string]any]).Items
	}
	if rows := list(contextSession(t, true)); len(rows) != 1 || rows[0]["name"] != eksContext {
		t.Fatalf("contexts = %v, want only %q", rows, eksContext)
	}
	if rows := list(contextSession(t, false)); len(rows) != 0 {
		t.Fatalf("switching off still lists contexts: %v", rows)
	}
}

func TestProxyPathsCarryTheSwitchedContext(t *testing.T) {
	s := contextSession(t, true)
	child, err := s.forContext(eksContext)
	if err != nil {
		t.Fatal(err)
	}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, nil, nil, nil).WithProxyPrefix("/p")
	link := proxyURLResult(rc, child, "services", "web", "app", "http:80")["url"].(string)
	want := "/p/context/" + url.PathEscape(eksContext) + "/services/web/app/http:80/"
	if link != want {
		t.Fatalf("proxy url %q, want %q", link, want)
	}

	u, _ := url.Parse(link + "index.html")
	sub := u.EscapedPath()[len("/p"):]
	path, _ := url.PathUnescape(sub)
	target, base, rest, rawRest, err := s.proxyContext("/p", path, sub)
	if err != nil {
		t.Fatal(err)
	}
	if target != child || base != "/p/context/"+url.PathEscape(eksContext) ||
		rest != "/services/web/app/http:80/index.html" || rawRest != "/services/web/app/http:80/index.html" {
		t.Fatalf("proxyContext: same %v, base %q, rest %q, raw %q", target == child, base, rest, rawRest)
	}
	if target, _, rest, _, _ := s.proxyContext("/p", "/services/web/app/http:80/", "/services/web/app/http:80/"); target != s || rest != "/services/web/app/http:80/" {
		t.Fatal("a path without a context segment must stay on the connection's context")
	}
	if _, _, _, _, err := contextSession(t, false).proxyContext("/p", path, sub); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("proxy into another context with switching off: %v", err)
	}
}
