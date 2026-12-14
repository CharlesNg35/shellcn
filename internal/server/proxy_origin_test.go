package server_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/config"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/session"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

// mintProxy asks the app for where to open connID's proxy and the code the
// opening window hands to it.
func (h *harness) mintProxy(t *testing.T, userID, connID, path string) (string, string, apiResp) {
	t.Helper()
	body, _ := json.Marshal(map[string]string{"path": path})
	resp := h.do(t, http.MethodPost, "/api/connections/"+connID+"/proxy-session", userID, strings.NewReader(string(body)))
	if resp.Status != http.StatusOK {
		return "", "", resp
	}
	var out struct {
		URL  string `json:"url"`
		Code string `json:"code"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil || out.URL == "" || out.Code == "" {
		t.Fatalf("proxy-session: bad body %s", resp.Body)
	}
	return out.URL, out.Code, resp
}

// handOver does what the handshake page does with a code an app window posted
// to it: redeem it same-origin on the proxy, naming the sender's origin.
func handOver(t *testing.T, c *http.Client, link, code, sender string) apiResp {
	t.Helper()
	u, _ := url.Parse(link)
	body, _ := json.Marshal(map[string]string{"code": code, "origin": sender, "next": u.Query().Get("next")})
	req, _ := http.NewRequest(http.MethodPost, u.Scheme+"://"+u.Host+u.Path, strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", u.Scheme+"://"+u.Host)
	return send(t, c, req)
}

// openProxy walks the browser flow: mint on the app, load the handshake page
// on the proxy origin, hand the code over from the app's origin, and land on
// the proxied page with the proxy cookie in a jar.
func (h *harness) openProxy(t *testing.T, userID, connID, path string) (apiResp, *http.Client) {
	t.Helper()
	link, code, resp := h.mintProxy(t, userID, connID, path)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar}
	if link == "" {
		return resp, client
	}
	if page := fetch(t, client, http.MethodGet, link); page.Status != http.StatusOK {
		return page, client
	}
	if done := handOver(t, client, link, code, h.ts.URL); done.Status != http.StatusNoContent {
		return done, client
	}
	u, _ := url.Parse(link)
	return fetch(t, client, http.MethodGet, u.Scheme+"://"+u.Host+u.Query().Get("next")), client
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
	link, _, resp := h.mintProxy(t, "op", "c-op", "/services/default/app/80/en/login")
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
	link, code, _ := h.mintProxy(t, "op", "c-op", "/app")
	if strings.Contains(link, code) || strings.Contains(link, "code=") {
		t.Fatalf("the code travels in the link %s", link)
	}
	first := handOver(t, http.DefaultClient, link, code, h.ts.URL)
	if first.Status != http.StatusNoContent {
		t.Fatalf("first hand-over: want 204, got %d (%s)", first.Status, first.Body)
	}
	setCookie := first.Header.Get("Set-Cookie")
	for _, want := range []string{auth.ProxyCookieName + "=", "Path=/api/connections/c-op/proxy/", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(setCookie, want) {
			t.Fatalf("proxy cookie %q lacks %q", setCookie, want)
		}
	}
	if again := handOver(t, http.DefaultClient, link, code, h.ts.URL); again.Status != http.StatusUnauthorized {
		t.Fatalf("replayed code: want 401, got %d", again.Status)
	}
}

// An attacker can send a victim a link to the proxy, or put their own code
// in it; neither signs the victim in.
func TestProxyAuthLinkAloneSignsNobodyIn(t *testing.T) {
	h := newHarness(t)
	link, code, _ := h.mintProxy(t, "op", "c-op", "/app")
	noFollow := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	page := fetch(t, noFollow, http.MethodGet, link)
	if page.Status != http.StatusOK || page.Header.Get("Set-Cookie") != "" {
		t.Fatalf("handshake page: %d, cookie %q", page.Status, page.Header.Get("Set-Cookie"))
	}
	csp := page.Header.Get("Content-Security-Policy")
	for _, want := range []string{"default-src 'none'", "script-src 'nonce-", "connect-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("handshake CSP %q lacks %q", csp, want)
		}
	}
	if page.Header.Get("Cache-Control") != "no-store" || page.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("handshake page caching or referrer headers: %v", page.Header)
	}
	planted := fetch(t, noFollow, http.MethodGet, link+"&code="+url.QueryEscape(code))
	if planted.Status != http.StatusUnauthorized || planted.Header.Get("Set-Cookie") != "" {
		t.Fatalf("GET with ?code=: want 401 and no cookie, got %d %q", planted.Status, planted.Header.Get("Set-Cookie"))
	}
	if ok := handOver(t, http.DefaultClient, link, code, h.ts.URL); ok.Status != http.StatusNoContent {
		t.Fatalf("a code offered in a link must stay unused: %d", ok.Status)
	}
}

func TestProxyCodeFromAnotherOriginIsRefused(t *testing.T) {
	h := newHarness(t)
	link, code, _ := h.mintProxy(t, "op", "c-op", "/app")
	if resp := handOver(t, http.DefaultClient, link, code, "https://evil.example"); resp.Status != http.StatusUnauthorized {
		t.Fatalf("code handed over by a foreign window: want 401, got %d", resp.Status)
	}
	u, _ := url.Parse(link)
	post := func(origin, contentType string) int {
		body, _ := json.Marshal(map[string]string{"code": code, "origin": h.ts.URL, "next": u.Query().Get("next")})
		req, _ := http.NewRequest(http.MethodPost, u.Scheme+"://"+u.Host+u.Path, strings.NewReader(string(body)))
		req.Header.Set("Content-Type", contentType)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		return send(t, http.DefaultClient, req).Status
	}
	if got := post("https://evil.example", "application/json"); got != http.StatusForbidden && got != http.StatusUnauthorized {
		t.Errorf("POST from another origin: want refused, got %d", got)
	}
	if got := post(h.ts.URL, "application/json"); got != http.StatusForbidden && got != http.StatusUnauthorized {
		t.Errorf("POST from the app origin itself: want refused, got %d", got)
	}
	if got := post("", "application/json"); got != http.StatusUnauthorized {
		t.Errorf("POST without Origin: want 401, got %d", got)
	}
	if got := post(u.Scheme+"://"+u.Host, "text/plain"); got != http.StatusUnsupportedMediaType {
		t.Errorf("form-style POST: want 415, got %d", got)
	}
	if ok := handOver(t, http.DefaultClient, link, code, h.ts.URL); ok.Status != http.StatusNoContent {
		t.Fatalf("refused attempts must not spend the code: %d", ok.Status)
	}
}

func TestProxyCodeBoundToConnectionAndProxyPaths(t *testing.T) {
	h := newHarness(t)
	link, code, _ := h.mintProxy(t, "op", "c-op", "/app")
	u, _ := url.Parse(link)
	for _, next := range []string{"/api/auth/me", "/api/connections/c-boom/proxy/app", "//evil.example/api/connections/c-op/proxy/", "/api/connections/c-op/proxy/../../../auth/me"} {
		q := u.Query()
		q.Set("next", next)
		u.RawQuery = q.Encode()
		if resp := handOver(t, http.DefaultClient, u.String(), code, h.ts.URL); resp.Status == http.StatusNoContent {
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
	link, code, resp := h.mintProxy(t, "op", "c-op", "/app")
	if link == "" {
		t.Fatalf("mint: %d %s", resp.Status, resp.Body)
	}
	u, _ := url.Parse(link)
	if !strings.HasSuffix(u.Host, ".proxy.example.com") || u.Scheme != "https" {
		t.Fatalf("link %s is not on the configured wildcard origin", link)
	}
	handOverAt := func(host, origin string) apiResp {
		body, _ := json.Marshal(map[string]string{"code": code, "origin": h.ts.URL, "next": u.Query().Get("next")})
		req, _ := http.NewRequest(http.MethodPost, h.ts.URL+u.Path, strings.NewReader(string(body)))
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", origin)
		return send(t, http.DefaultClient, req)
	}

	// The app listener routes the proxy host to the proxy handler.
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+u.RequestURI(), nil)
	req.Host = u.Host
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusOK {
		t.Fatalf("proxy host on app listener: want 200, got %d (%s)", resp.Status, resp.Body)
	}

	// Another connection's subdomain cannot be used for c-op.
	if resp := handOverAt("c0000.proxy.example.com", "https://c0000.proxy.example.com"); resp.Status != http.StatusNotFound {
		t.Fatalf("foreign subdomain: want 404, got %d", resp.Status)
	}

	// Its own host gets a __Host- cookie, which sibling hosts cannot plant.
	done := handOverAt(u.Host, "https://"+u.Host)
	if done.Status != http.StatusNoContent {
		t.Fatalf("hand-over on the connection's host: want 204, got %d (%s)", done.Status, done.Body)
	}
	setCookie := done.Header.Get("Set-Cookie")
	for _, want := range []string{auth.ProxyHostCookieName + "=", "Path=/;", "Secure", "HttpOnly", "SameSite=Strict"} {
		if !strings.Contains(setCookie+";", want) {
			t.Errorf("proxy cookie %q lacks %q", setCookie, want)
		}
	}
	if strings.Contains(strings.ToLower(setCookie), "domain=") {
		t.Errorf("a __Host- cookie must not name a domain: %q", setCookie)
	}
	token := strings.TrimPrefix(strings.SplitN(setCookie, ";", 2)[0], auth.ProxyHostCookieName+"=")
	req, _ = http.NewRequest(http.MethodGet, h.ts.URL+"/api/connections/c-op/proxy/app", nil)
	req.Host = u.Host
	req.AddCookie(&http.Cookie{Name: auth.ProxyHostCookieName, Value: token})
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusOK {
		t.Fatalf("proxied page with the __Host- cookie: want 200, got %d (%s)", resp.Status, resp.Body)
	}

	// A sibling host can set the plain cookie name for the parent domain, so
	// that name carries no grant here.
	req, _ = http.NewRequest(http.MethodGet, h.ts.URL+"/api/connections/c-op/proxy/app", nil)
	req.Host = u.Host
	req.AddCookie(&http.Cookie{Name: auth.ProxyCookieName, Value: token})
	if resp := send(t, http.DefaultClient, req); resp.Status != http.StatusUnauthorized {
		t.Fatalf("plain proxy cookie on a per-connection host: want 401, got %d", resp.Status)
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
