package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/config"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

// mintProxyURL asks the app for the link that opens connID's proxy.
func (h *harness) mintProxyURL(t *testing.T, userID, connID, path string) (string, apiResp) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path})
	resp := h.do(t, http.MethodPost, "/api/connections/"+connID+"/proxy-session", userID, strings.NewReader(string(body)))
	if resp.Status != http.StatusOK {
		return "", resp
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil || out.URL == "" {
		t.Fatalf("proxy-session: bad body %s", resp.Body)
	}
	return out.URL, resp
}

// openProxy walks the browser flow: mint on the app, follow the link to the
// proxy origin, land on the proxied page with the proxy cookie in a jar.
func (h *harness) openProxy(t *testing.T, userID, connID, path string) (apiResp, *http.Client) {
	t.Helper()
	link, resp := h.mintProxyURL(t, userID, connID, path)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if link == "" {
		return resp, client
	}
	return fetch(t, client, http.MethodGet, link), client
}

func fetch(t *testing.T, c *http.Client, method, target string) apiResp {
	t.Helper()
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	return send(t, c, req)
}

func send(t *testing.T, c *http.Client, req *http.Request) apiResp {
	t.Helper()
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", req.Method, req.URL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return apiResp{Status: resp.StatusCode, Body: b, Header: resp.Header.Clone()}
}

func TestProxyOriginOpensConnectionProxy(t *testing.T) {
	h := newHarness(t)
	link, resp := h.mintProxyURL(t, "op", "c-op", "/services/default/app/80/en/login")
	if link == "" {
		t.Fatalf("mint: %d %s", resp.Status, resp.Body)
	}
	u, _ := url.Parse(link)
	if p, _ := url.Parse(h.proxy.URL); u.Host != p.Host {
		t.Fatalf("link %s is not on the proxy origin %s", link, h.proxy.URL)
	}

	resp, client := h.openProxy(t, "op", "c-op", "/services/default/app/80/en/login")
	if resp.Status != http.StatusOK || string(resp.Body) != "proxied:/services/default/app/80/en/login" {
		t.Fatalf("proxied page: %d %q", resp.Status, resp.Body)
	}
	snap, ok := h.pluginSessions.Status(session.Key{ConnectionID: "c-op", ActorScope: "op"})
	if !ok || snap.State != session.StateConnected {
		t.Fatal("opening the proxy should create a live session")
	}

	// A proxied app cannot carry the app's CSRF token; the proxy cookie, which
	// is strict same-site and bound to this connection, authorizes its writes.
	post := fetch(t, client, http.MethodPost, h.proxy.URL+"/api/connections/c-op/proxy/services/default/app/8080/api/items?token=secret")
	if post.Status != http.StatusOK {
		t.Fatalf("proxied POST: %d %s", post.Status, post.Body)
	}

	rows, _ := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.proxy"})
	paths := map[string]bool{}
	for _, row := range rows {
		paths[row.Params["path"]] = true
	}
	if !paths["/services/default/app/80/en/login"] || !paths["/services/default/app/8080/api/items"] {
		t.Fatalf("proxy audit paths = %v, want each request's path without its query", paths)
	}
}

func TestAppOriginNeverServesProxiedContent(t *testing.T) {
	h := newHarness(t)
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/proxy/app", "op", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("app origin proxy: want 404, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestProxyOriginRejectsAppSession(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest(http.MethodGet, h.proxy.URL+"/api/connections/c-op/proxy/app", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID})
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusUnauthorized {
		t.Fatalf("app session on proxy origin: want 401, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestProxySessionMintRequiresCSRF(t *testing.T) {
	h := newHarness(t)
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/connections/c-op/proxy-session", strings.NewReader(`{}`))
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID})
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusForbidden {
		t.Fatalf("mint without CSRF: want 403, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestProxyCodeIsSingleUse(t *testing.T) {
	h := newHarness(t)
	link, _ := h.mintProxyURL(t, "op", "c-op", "/app")
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	first := fetch(t, noFollow, http.MethodGet, link)
	if first.Status != http.StatusSeeOther {
		t.Fatalf("first redeem: want 303, got %d", first.Status)
	}
	if got := first.Header.Get("Location"); got != "/api/connections/c-op/proxy/app" {
		t.Fatalf("redirect to %q", got)
	}
	setCookie := first.Header.Get("Set-Cookie")
	for _, want := range []string{auth.ProxyCookieName + "=", "Path=/api/connections/c-op/proxy/", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(setCookie, want) {
			t.Fatalf("proxy cookie %q lacks %q", setCookie, want)
		}
	}
	if again := fetch(t, noFollow, http.MethodGet, link); again.Status != http.StatusUnauthorized {
		t.Fatalf("replayed code: want 401, got %d", again.Status)
	}
}

func TestProxyCodeBoundToConnectionAndProxyPaths(t *testing.T) {
	h := newHarness(t)
	link, _ := h.mintProxyURL(t, "op", "c-op", "/app")
	u, _ := url.Parse(link)
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for _, next := range []string{"/api/auth/me", "/api/connections/c-boom/proxy/app", "//evil.example/api/connections/c-op/proxy/", "/api/connections/c-op/proxy/../../../auth/me"} {
		q := u.Query()
		q.Set("next", next)
		u.RawQuery = q.Encode()
		if resp := fetch(t, noFollow, http.MethodGet, u.String()); resp.Status == http.StatusSeeOther {
			t.Errorf("next %q was accepted", next)
		}
	}
}

func TestProxyCookieScopedToItsConnection(t *testing.T) {
	h := newHarness(t)
	_, client := h.openProxy(t, "op", "c-op", "/app")
	opProxy, _ := url.Parse(h.proxy.URL + "/api/connections/c-op/proxy/")
	var token string
	for _, c := range client.Jar.Cookies(opProxy) {
		if c.Name == auth.ProxyCookieName {
			token = c.Value
		}
	}
	if token == "" {
		t.Fatal("no proxy cookie in jar")
	}
	req, _ := http.NewRequest(http.MethodGet, h.proxy.URL+"/api/connections/c-boom/proxy/app", nil)
	req.AddCookie(&http.Cookie{Name: auth.ProxyCookieName, Value: token})
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusUnauthorized {
		t.Fatalf("c-op proxy cookie on c-boom: want 401, got %d", resp.Status)
	}
}

func TestProxySessionEndsWithAppLogout(t *testing.T) {
	h := newHarness(t)
	_, client := h.openProxy(t, "op", "c-op", "/app")
	if resp := fetch(t, client, http.MethodGet, h.proxy.URL+"/api/connections/c-op/proxy/app"); resp.Status != http.StatusOK {
		t.Fatalf("before logout: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodPost, "/api/auth/logout", "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("logout: %d", resp.Status)
	}
	if resp := fetch(t, client, http.MethodGet, h.proxy.URL+"/api/connections/c-op/proxy/app"); resp.Status != http.StatusUnauthorized {
		t.Fatalf("after logout: want 401, got %d", resp.Status)
	}
}

// A proxy plugin must never see the gateway's session, CSRF token or prefix
// marker: whatever it forwards upstream would reach the workload.
func TestProxyOriginHidesGatewayCredentialsFromPlugin(t *testing.T) {
	h := newHarness(t)
	_, client := h.openProxy(t, "op", "c-op", "/app")
	req, _ := http.NewRequest(http.MethodGet, h.proxy.URL+"/api/connections/c-op/proxy/echo-credentials", nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID})
	req.AddCookie(&http.Cookie{Name: "app_sid", Value: "upstream"})
	req.AddCookie(&http.Cookie{Name: webproxy.PrefixCookieName, Value: "marker"})
	req.Header.Set(auth.CSRFHeader, h.sessions["op"].CSRFToken)
	resp := send(t, client, req)
	if resp.Status != http.StatusOK {
		t.Fatalf("want 200, got %d (%s)", resp.Status, resp.Body)
	}
	if got, want := string(resp.Body), "cookie=app_sid=upstream|csrf="; got != want {
		t.Fatalf("plugin saw %q, want %q", got, want)
	}
}

// A sibling origin can toss extra session cookies at the app. Junk copies must
// not log the user out, and two real sessions must not be guessed between.
func TestSessionCookieTossing(t *testing.T) {
	h := newHarness(t)
	me := func(cookies ...*http.Cookie) int {
		req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/api/auth/me", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		return send(t, http.DefaultClient, req).Status
	}
	junk := &http.Cookie{Name: auth.SessionCookieName, Value: "x"}
	mine := &http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID}
	theirs := &http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op2"].ID}
	if got := me(junk, mine); got != http.StatusOK {
		t.Errorf("junk cookie first: want 200, got %d", got)
	}
	if got := me(mine, junk); got != http.StatusOK {
		t.Errorf("junk cookie last: want 200, got %d", got)
	}
	if got := me(theirs, mine); got != http.StatusUnauthorized {
		t.Errorf("two users' sessions: want 401, got %d", got)
	}
}

func TestDedicatedProxyOriginRouting(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) {
		d.ProxyOrigin = &config.ProxyOrigin{Scheme: "https", Host: "proxy.example.com", Wildcard: true}
	})
	link, resp := h.mintProxyURL(t, "op", "c-op", "/app")
	if link == "" {
		t.Fatalf("mint: %d %s", resp.Status, resp.Body)
	}
	u, _ := url.Parse(link)
	if !strings.HasSuffix(u.Host, ".proxy.example.com") || u.Scheme != "https" {
		t.Fatalf("link %s is not on the configured wildcard origin", link)
	}
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	// The app listener routes the proxy host to the proxy handler.
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+u.RequestURI(), nil)
	req.Host = u.Host
	if resp := send(t, noFollow, req); resp.Status != http.StatusSeeOther {
		t.Fatalf("proxy host on app listener: want 303, got %d (%s)", resp.Status, resp.Body)
	}

	// Another connection's subdomain cannot be used for c-op.
	link2, _ := h.mintProxyURL(t, "op", "c-op", "/app")
	u2, _ := url.Parse(link2)
	req, _ = http.NewRequest(http.MethodGet, h.ts.URL+u2.RequestURI(), nil)
	req.Host = "c0000.proxy.example.com"
	if resp := send(t, noFollow, req); resp.Status != http.StatusNotFound {
		t.Fatalf("foreign subdomain: want 404, got %d", resp.Status)
	}
}

func proxyCookieOf(t *testing.T, h *harness, client *http.Client, connID string) *http.Cookie {
	t.Helper()
	u, _ := url.Parse(h.proxy.URL + "/api/connections/" + connID + "/proxy/")
	for _, c := range client.Jar.Cookies(u) {
		if c.Name == auth.ProxyCookieName {
			return &http.Cookie{Name: c.Name, Value: c.Value}
		}
	}
	t.Fatal("no proxy cookie in jar")
	return nil
}

// A proxied app sharing the proxy origin can plant another user's proxy cookie
// for a connection. The victim's requests must never run as that user.
func TestProxyCookieFixationIsRefused(t *testing.T) {
	h := newHarness(t)
	if err := h.store.Grants.Create(context.Background(), &models.Grant{ID: "g-fix", ConnectionID: "c-op", SubjectID: "op2", Access: models.AccessPrivileged}); err != nil {
		t.Fatal(err)
	}
	_, mineClient := h.openProxy(t, "op", "c-op", "/app")
	theirs, theirClient := h.openProxy(t, "op2", "c-op", "/app")
	if theirs.Status != http.StatusOK {
		t.Fatalf("op2 opening the shared proxy: %d %s", theirs.Status, theirs.Body)
	}
	mine := proxyCookieOf(t, h, mineClient, "c-op")
	planted := proxyCookieOf(t, h, theirClient, "c-op")
	get := func(cookies ...*http.Cookie) int {
		req, _ := http.NewRequest(http.MethodGet, h.proxy.URL+"/api/connections/c-op/proxy/app", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		return send(t, http.DefaultClient, req).Status
	}
	if got := get(mine); got != http.StatusOK {
		t.Fatalf("own proxy cookie: want 200, got %d", got)
	}
	if got := get(planted, mine); got != http.StatusUnauthorized {
		t.Errorf("planted cookie first: want 401, got %d", got)
	}
	if got := get(mine, planted); got != http.StatusUnauthorized {
		t.Errorf("planted cookie last: want 401, got %d", got)
	}
	app := &http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID}
	if got := get(app, mine); got != http.StatusOK {
		t.Errorf("own proxy cookie with own app session: want 200, got %d", got)
	}
	if got := get(app, planted); got != http.StatusUnauthorized {
		t.Errorf("another user's proxy cookie beside the app session: want 401, got %d", got)
	}
	plantedApp := &http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op2"].ID}
	if got := get(app, plantedApp, planted); got != http.StatusUnauthorized {
		t.Errorf("planted app session and proxy grant beside the victim's session: want 401, got %d", got)
	}
	if got := get(plantedApp, app, mine); got != http.StatusUnauthorized {
		t.Errorf("own grant while a second user's app session is planted: want 401, got %d", got)
	}
	if got := get(&http.Cookie{Name: auth.SessionCookieName, Value: "not-a-session"}, mine); got != http.StatusUnauthorized {
		t.Errorf("an app session cookie that resolves to no session: want 401, got %d", got)
	}
	newer := h.sessionMgr.Create("op")
	if got := get(&http.Cookie{Name: auth.SessionCookieName, Value: newer.ID}, mine); got != http.StatusUnauthorized {
		t.Errorf("a grant minted by another session of the same user: want 401, got %d", got)
	}
}

type floodReply struct {
	status  int
	header  http.Header
	body    string
	cookies []*http.Cookie
}

func sendWithCookies(t *testing.T, req *http.Request, junk string, n int, cookies ...*http.Cookie) floodReply {
	t.Helper()
	for i := range n {
		req.AddCookie(&http.Cookie{Name: junk, Value: fmt.Sprintf("junk-%d", i)})
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	return floodReply{resp.StatusCode, resp.Header, string(body), resp.Cookies()}
}

func expiries(t *testing.T, label string, cookies []*http.Cookie) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, c := range cookies {
		if c.MaxAge >= 0 {
			t.Errorf("%s set cookie %s instead of expiring it", label, c.Name)
		}
		out[c.Name+" "+c.Path+" "+c.Domain] = true
	}
	return out
}

func TestCookieFloodIsRefusedAndOnlyShellCNCookiesExpired(t *testing.T) {
	h := newHarness(t)
	_, client := h.openProxy(t, "op", "c-op", "/app")
	mine := proxyCookieOf(t, h, client, "c-op")
	app := &http.Cookie{Name: auth.SessionCookieName, Value: h.sessions["op"].ID}
	foreign := &http.Cookie{Name: "sso_session", Value: "other-app"}
	get := func(url string) *http.Request {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		return req
	}
	proxyURL := h.proxy.URL + "/api/connections/c-op/proxy/app"
	if got := sendWithCookies(t, get(proxyURL), auth.ProxyCookieName, 3, mine); got.status != http.StatusOK {
		t.Fatalf("a few stray cookies must not lock the user out: %d", got.status)
	}
	for _, tc := range []struct {
		url, junk string
		want      []string
	}{
		{proxyURL, auth.ProxyCookieName, []string{auth.ProxyCookieName + " / ", auth.ProxyCookieName + " /api/connections/c-op/proxy/ ", auth.SessionCookieName + " / "}},
		{h.ts.URL + "/api/auth/me", auth.SessionCookieName, []string{auth.SessionCookieName + " / "}},
	} {
		got := sendWithCookies(t, get(tc.url), tc.junk, server.MaxAuthCookies, mine, app, foreign)
		if got.status != http.StatusBadRequest || got.header.Get("Clear-Site-Data") != "" {
			t.Errorf("%s: got %d, Clear-Site-Data %q; want 400 and no site-wide clearing", tc.url, got.status, got.header.Get("Clear-Site-Data"))
		}
		if !strings.Contains(got.body, "clear this site's cookies") {
			t.Errorf("%s: the refusal does not tell the user to clear the site's cookies: %q", tc.url, got.body)
		}
		expired := expiries(t, tc.url, got.cookies)
		for _, key := range tc.want {
			if !expired[key] {
				t.Errorf("%s: no expiry for %q among %v", tc.url, key, expired)
			}
		}
		for key := range expired {
			if strings.HasPrefix(key, "sso_session") || strings.HasPrefix(key, auth.SessionCookieNameFor(true)) {
				t.Errorf("%s expired %q", tc.url, key)
			}
		}
	}
}

// The refusal runs before sign-in, so what it sends must not grow with the
// request: a long Host or path once produced tens of thousands of headers.
func TestACookieFloodReplyStaysSmallWhateverTheRequest(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.PublicURL = &url.URL{Scheme: "http", Host: "shellcn.example.com"} })
	host := strings.Repeat("a.", 8000) + "example.com"
	path := "/api/connections/c-op/proxy" + strings.Repeat("/x", 500)
	for _, tc := range []struct{ url, junk string }{
		{h.ts.URL + path, auth.SessionCookieName},
		{h.proxy.URL + path, auth.ProxyCookieName},
	} {
		req, _ := http.NewRequest(http.MethodGet, tc.url, nil)
		req.Host = host
		start := time.Now()
		got := sendWithCookies(t, req, tc.junk, server.MaxAuthCookies+1)
		elapsed := time.Since(start)
		if got.status != http.StatusBadRequest {
			t.Fatalf("%s: got %d, want 400", tc.url, got.status)
		}
		if n := len(got.header.Values("Set-Cookie")); n > 4 {
			t.Errorf("%s: %d Set-Cookie headers for a %d-byte Host, want at most 4", tc.url, n, len(host))
		}
		if elapsed > 2*time.Second {
			t.Errorf("%s: the refusal took %s", tc.url, elapsed)
		}
		expired := expiries(t, tc.url, got.cookies)
		if !expired[auth.SessionCookieName+" / shellcn.example.com"] {
			t.Errorf("%s: no expiry on the configured public host among %v", tc.url, expired)
		}
	}
}

// Over HTTPS the session is read only from the __Host- cookie, which a sibling
// site cannot set, so plain session cookies it plants cannot sign the user out.
func TestPlantedPlainSessionCookiesCannotSignOutAnHTTPSUser(t *testing.T) {
	h := newHarness(t, func(d *server.Deps) { d.PublicURL = &url.URL{Scheme: "https", Host: "shellcn.example.com"} })
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/api/auth/me", nil)
	own := &http.Cookie{Name: auth.SessionCookieNameFor(true), Value: h.sessions["op"].ID}
	got := sendWithCookies(t, req, auth.SessionCookieNameFor(false), server.MaxAuthCookies+1, own)
	if got.status != http.StatusOK {
		t.Fatalf("planted plain session cookies over HTTPS: got %d %s, want 200", got.status, got.body)
	}
	if len(got.cookies) != 0 {
		t.Fatalf("the reply changed cookies: %v", got.cookies)
	}
	if _, ok := h.sessionMgr.Get(h.sessions["op"].ID); !ok {
		t.Fatal("the user's session ended")
	}
}
