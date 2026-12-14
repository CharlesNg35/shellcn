package webproxy_test

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"

	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

// gzipBytes returns s gzip-compressed, for upstreams that serve precompressed
// assets even though the proxy asked for identity.
func gzipBytes(t *testing.T, s string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := io.WriteString(gz, s); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestIsTLSPort(t *testing.T) {
	tls := []int{443, 8443, 9443, 10443, 4443}
	for _, p := range tls {
		if !webproxy.IsTLSPort(p) {
			t.Errorf("IsTLSPort(%d) = false, want true", p)
		}
	}
	plain := []int{80, 8080, 3000, 8000, 5000, 22}
	for _, p := range plain {
		if webproxy.IsTLSPort(p) {
			t.Errorf("IsTLSPort(%d) = true, want false", p)
		}
	}
}

// Serve proxying straight to the app (no SourcePrefix) must prefix bare
// root-relative URLs, inject the base + runtime-asset shim, and drop framing/CSP.
func TestServeRewritesHTMLUnderPrefix(t *testing.T) {
	var base *url.URL
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		// A bare "/" home link, a deep link, and a form whose action is an absolute
		// URL built from the host we gave the app.
		_, _ = io.WriteString(w, `<html><head><title>x</title></head><body>`+
			`<a href="/">home</a><a href="/dashboard">d</a>`+
			`<form action="`+base.String()+`/web/login" method="post"></form></body></html>`)
	}))
	defer upstream.Close()
	base, _ = url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	if !strings.Contains(body, `href="/proxy/x/dashboard"`) {
		t.Fatalf("root-relative link not prefixed: %s", body)
	}
	if !strings.Contains(body, `href="/proxy/x/"`) {
		t.Fatalf("bare root link not prefixed: %s", body)
	}
	if !strings.Contains(body, `action="/proxy/x/web/login"`) {
		t.Fatalf("absolute upstream form action not mapped to prefix: %s", body)
	}
	if rec.Header().Get("Content-Security-Policy") != "" {
		t.Fatal("CSP should be dropped so the shim/assets load")
	}
	if !strings.Contains(body, "HTMLScriptElement.prototype") {
		t.Fatalf("shim does not rewrite runtime-injected asset URLs: %s", body)
	}
	if !strings.Contains(body, "Location.prototype") {
		t.Fatalf("shim does not keep JS location navigations under the prefix: %s", body)
	}
	if !strings.Contains(body, "HTMLAnchorElement.prototype") {
		t.Fatalf("shim does not rewrite JS-set anchor navigations: %s", body)
	}
	if !strings.Contains(body, `location.protocol==="https:"?"wss://":"ws://"`) {
		t.Fatalf("shim does not rewrite absolute WebSocket URLs for the public host: %s", body)
	}
	for _, want := range []string{
		"function fixu(u)",
		"var swr=function",
		"u=fixu(u)",
		"n.scope=fix(o.scope)",
		"n2.scope=fixu(o.scope)",
		`Object.defineProperty(swc,"register"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("service worker registration shim missing %q in %s", want, body)
		}
	}
}

// A redirect Location is mapped back under the prefix whether it is root-relative
// (incl. bare "/") or an absolute URL on the host the app was told to use.
func TestServeRewritesRedirectLocation(t *testing.T) {
	cases := map[string]string{
		"/web":               "/proxy/x/web",
		"/":                  "/proxy/x/",
		"UPSTREAM/web/login": "/proxy/x/web/login",
	}
	for loc, want := range cases {
		var base *url.URL
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			target := loc
			if strings.HasPrefix(loc, "UPSTREAM") {
				target = base.String() + strings.TrimPrefix(loc, "UPSTREAM")
			}
			w.Header().Set("Location", target)
			w.WriteHeader(http.StatusFound)
		}))
		base, _ = url.Parse(upstream.URL)

		rec := httptest.NewRecorder()
		webproxy.Serve(rec, httptest.NewRequest(http.MethodPost, "/", nil), webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/web/login", PublicPrefix: "/proxy/x",
		})
		if got := rec.Header().Get("Location"); got != want {
			t.Errorf("Location %q rewritten to %q, want %q", loc, got, want)
		}
		upstream.Close()
	}
}

// A server redirect to the public host (an app that built the URL from
// X-Forwarded-Host) maps back under the prefix; an external redirect is left alone.
func TestServeRewritesPublicHostRedirect(t *testing.T) {
	cases := map[string]string{
		"https://app.example.com/login":          "/proxy/x/login",
		"//app.example.com/login":                "/proxy/x/login",
		"https://accounts.google.com/o/oauth2?a": "https://accounts.google.com/o/oauth2?a",
	}
	for loc, want := range cases {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusFound)
		}))
		base, _ := url.Parse(upstream.URL)
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Host = "app.example.com"
		rec := httptest.NewRecorder()
		webproxy.Serve(rec, req, webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
		})
		if got := rec.Header().Get("Location"); got != want {
			t.Errorf("Location %q rewritten to %q, want %q", loc, got, want)
		}
		upstream.Close()
	}
}

// An absolute self-link on the public host in an HTML body maps back under prefix.
func TestServeRewritesPublicHostLinkInBody(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body><a href="https://app.example.com/page">p</a></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Host = "app.example.com"
	rec := httptest.NewRecorder()
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})
	if body := rec.Body.String(); !strings.Contains(body, `href="/proxy/x/page"`) {
		t.Fatalf("public-host link not mapped: %s", body)
	}
}

// An upstream cookie Domain is dropped so the browser keeps the cookie.
func TestServeDropsCookieDomain(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "sid=abc; Domain=pod.local; Path=/; HttpOnly")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})
	got := strings.Join(rec.Result().Header.Values("Set-Cookie"), "\n")
	if strings.Contains(got, "Domain") {
		t.Fatalf("Domain not dropped: %q", got)
	}
	if !strings.Contains(got, "sid=abc; Path=/proxy/x; HttpOnly") {
		t.Fatalf("cookie not scoped to prefix: %q", got)
	}
}

// When the upstream injects its own SourcePrefix (the API server proxy), those
// URLs map back to the public prefix and bare ones get prefixed once.
func TestServeMapsSourcePrefix(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body><script src="/src/app.js"></script><a href="/page">p</a></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x", SourcePrefix: "/src",
	})

	body := rec.Body.String()
	if !strings.Contains(body, `src="/proxy/x/app.js"`) {
		t.Fatalf("source prefix not mapped to public prefix: %s", body)
	}
	if strings.Contains(body, "/src/app.js") {
		t.Fatalf("source-prefixed URL leaked: %s", body)
	}
	if !strings.Contains(body, `href="/proxy/x/page"`) {
		t.Fatalf("bare root-relative link not prefixed: %s", body)
	}
}

func TestServeRewritesCSSAndSrcset(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".css") {
			w.Header().Set("Content-Type", "text/css")
			_, _ = io.WriteString(w, `a{background:url(/img/bg.png)}b{background:url("//cdn/x.png")}`)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body><img srcset="/a.png 1x, /b.png 2x"></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	css := httptest.NewRecorder()
	webproxy.Serve(css, httptest.NewRequest(http.MethodGet, "/x.css", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/x.css", PublicPrefix: "/proxy/x",
	})
	if b := css.Body.String(); !strings.Contains(b, "url(/proxy/x/img/bg.png)") || !strings.Contains(b, `url("//cdn/x.png")`) {
		t.Fatalf("css url() rewrite wrong: %s", b)
	}

	html := httptest.NewRecorder()
	webproxy.Serve(html, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})
	if b := html.Body.String(); !strings.Contains(b, `srcset="/proxy/x/a.png 1x, /proxy/x/b.png 2x"`) {
		t.Fatalf("srcset rewrite wrong: %s", b)
	}
}

func TestServeRewritesJavaScriptServiceWorkerImports(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = io.WriteString(w, "importScripts (`/workbox-v7.4.0/workbox-sw.js`);function escape(e){return e.replace(/\"/g,\"&quot;\")}")
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
	req.Header.Set("Service-Worker", "script")
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/sw.js", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	if !strings.Contains(body, "importScripts (`/proxy/x/workbox-v7.4.0/workbox-sw.js`)") {
		t.Fatalf("service worker importScripts URL not prefixed: %s", body)
	}
	if !strings.Contains(body, `replace(/"/g,"&quot;")`) {
		t.Fatalf("javascript regex literal was corrupted: %s", body)
	}
	if !strings.Contains(body, "self.importScripts=wi") {
		t.Fatalf("service worker runtime importScripts shim not prepended: %s", body)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("service worker Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("Service-Worker-Allowed"); got != "/proxy/x/" {
		t.Fatalf("Service-Worker-Allowed = %q, want proxy scope", got)
	}
}

// Runtime-built importScripts URLs need the worker shim before the first call.
func TestServeShimsRuntimeConstructedImportScripts(t *testing.T) {
	const worker = "function N(){return\"/\".endsWith(\"/\")?\"/\":\"//\"}" +
		"const U=N(),T=\"v7.4.0\";importScripts(`${U}workbox-${T}/workbox-sw.js`);" +
		"workbox.setConfig({modulePathPrefix:`${U}workbox-${T}`});"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = io.WriteString(w, worker)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
	req.Header.Set("Service-Worker", "script")
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/sw.js", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	if !strings.Contains(body, "self.importScripts=wi") || !strings.Contains(body, "var p=\"/proxy/x\"") {
		t.Fatalf("runtime shim missing or wrong prefix: %s", body)
	}
	shimAt := strings.Index(body, "self.importScripts=wi")
	callAt := strings.Index(body, "importScripts(`${U}")
	if shimAt < 0 || callAt < 0 || shimAt > callAt {
		t.Fatalf("shim must be prepended before the worker's importScripts call: shim@%d call@%d", shimAt, callAt)
	}
	// The runtime-built URL is left intact — the shim, not a text rewrite, fixes it.
	if !strings.Contains(body, "importScripts(`${U}workbox-${T}/workbox-sw.js`)") {
		t.Fatalf("template-literal importScripts should be untouched: %s", body)
	}
}

// Importless workers and non-worker /sw.js assets are not rewritten.
func TestServeLeavesImportlessWorkerAndNonWorkerUntouched(t *testing.T) {
	const worker = `"use strict";self.addEventListener("fetch",function(e){});`
	t.Run("importless worker with header", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, worker)
		}))
		defer upstream.Close()
		base, _ := url.Parse(upstream.URL)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
		req.Header.Set("Service-Worker", "script")
		webproxy.Serve(rec, req, webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/sw.js", PublicPrefix: "/proxy/x",
		})
		if body := rec.Body.String(); body != worker {
			t.Fatalf("importless worker altered: %q", body)
		}
	})
	t.Run("sw.js path without header is not a worker", func(t *testing.T) {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, `importScripts("/x.js");`)
		}))
		defer upstream.Close()
		base, _ := url.Parse(upstream.URL)
		rec := httptest.NewRecorder()
		// No Service-Worker header: the filename alone must not trigger worker handling.
		webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/sw.js", nil), webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/sw.js", PublicPrefix: "/proxy/x",
		})
		if body := rec.Body.String(); body != `importScripts("/x.js");` {
			t.Fatalf("non-worker /sw.js was rewritten: %q", body)
		}
		if got := rec.Header().Get("Service-Worker-Allowed"); got != "" {
			t.Fatalf("non-worker got worker headers: %q", got)
		}
	})
}

func TestServeDoesNotRewriteNormalJavaScriptBundle(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = io.WriteString(w, `importScripts("/worker-helper.js");function escape(e){return e.replace(/"/g,"&quot;")}`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/assets/app.js", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	if !strings.Contains(body, `importScripts("/worker-helper.js")`) {
		t.Fatalf("normal javascript bundle should not be rewritten: %s", body)
	}
	if !strings.Contains(body, `replace(/"/g,"&quot;")`) {
		t.Fatalf("normal javascript regex literal was corrupted: %s", body)
	}
}

// An upstream that ignores Accept-Encoding: identity and serves a gzip-compressed
// body must still be decoded, rewritten, and re-emitted as identity — otherwise the
// browser inflates the untouched bytes back to the original, un-rewritten content.
func TestServeDecodesGzippedServiceWorker(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gzipBytes(t, `importScripts("/workbox-v7.4.0/workbox-sw.js");`))
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/sw.js", nil)
	req.Header.Set("Service-Worker", "script")
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/sw.js", PublicPrefix: "/proxy/x",
	})

	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty (re-emitted as identity)", got)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "importScripts(\"/proxy/x/workbox-v7.4.0/workbox-sw.js\")") {
		t.Fatalf("gzipped service worker importScripts not prefixed: %q", body)
	}
}

// A gzip-compressed HTML page must be decoded so the runtime shim is injected.
func TestServeDecodesGzippedHTML(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "gzip")
		_, _ = w.Write(gzipBytes(t, `<html><head></head><body><a href="/app">go</a></body></html>`))
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	if !strings.Contains(body, `href="/proxy/x/app"`) {
		t.Fatalf("gzipped HTML not rewritten: %q", body)
	}
	if !strings.Contains(body, "<script>(function(){var p=") {
		t.Fatalf("runtime shim not injected into gzipped HTML: %q", body)
	}
}

// An encoding the proxy cannot decode is passed through untouched rather than
// corrupted: the bytes and their Content-Encoding are left intact.
func TestServePassesThroughUndecodableEncoding(t *testing.T) {
	const raw = "zstd-compressed-bytes"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "zstd")
		_, _ = io.WriteString(w, raw)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	if got := rec.Header().Get("Content-Encoding"); got != "zstd" {
		t.Fatalf("Content-Encoding = %q, want zstd (left intact)", got)
	}
	if body := rec.Body.String(); body != raw {
		t.Fatalf("undecodable body was altered: %q", body)
	}
}

// A brotli-compressed body (common for precompressed Vite/webpack assets) is decoded,
// rewritten, and re-emitted as identity.
func TestServeDecodesBrotliHTML(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var buf bytes.Buffer
		bw := brotli.NewWriter(&buf)
		_, _ = io.WriteString(bw, `<html><head></head><body><a href="/app">go</a></body></html>`)
		_ = bw.Close()
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Content-Encoding", "br")
		_, _ = w.Write(buf.Bytes())
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want empty (re-emitted as identity)", got)
	}
	if body := rec.Body.String(); !strings.Contains(body, `href="/proxy/x/app"`) {
		t.Fatalf("brotli HTML not rewritten: %q", body)
	}
}

func TestServeRewritesSingleQuotedHTMLURLs(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head><meta http-equiv='refresh' content='0; url=/next'></head><body>`+
			`<a href='/'>home</a><script src='/app.js'></script><img srcset='/a.png 1x, /b.png 2x'></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	body := rec.Body.String()
	for _, want := range []string{
		`href='/proxy/x/'`,
		`src='/proxy/x/app.js'`,
		`srcset='/proxy/x/a.png 1x, /proxy/x/b.png 2x'`,
		`content='0; url=/proxy/x/next'`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("single-quoted URL rewrite missing %q in %s", want, body)
		}
	}
}

func TestServeRewritesBareAndScriptRootNavigations(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Refresh", "0; url=/admin/next.php")
		_, _ = io.WriteString(w, `<html><head></head><body>`+
			`<a href=/admin/company.php?mainmenu=home&action=edit>company</a>`+
			`<script>location.href="/admin/company.php?mainmenu=home&action=edit";window.open('/admin/new.php');</script>`+
			`</body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	if got := rec.Header().Get("Refresh"); got != "0; url=/proxy/x/admin/next.php" {
		t.Fatalf("Refresh = %q, want proxied URL", got)
	}
	body := rec.Body.String()
	for _, want := range []string{
		`href=/proxy/x/admin/company.php?mainmenu=home&action=edit`,
		`location.href="/proxy/x/admin/company.php?mainmenu=home&action=edit"`,
		`window.open('/proxy/x/admin/new.php')`,
		`addEventListener("click"`,
		`window.open=function`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("rewrite missing %q in %s", want, body)
		}
	}
}

func TestServeMarksProxyPrefixCookie(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})

	var found bool
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name != webproxy.PrefixCookieName {
			continue
		}
		found = true
		if cookie.Value != "%2Fproxy%2Fx" || cookie.Path != "/" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
			t.Fatalf("proxy prefix cookie = %#v", cookie)
		}
	}
	if !found {
		t.Fatalf("missing %s cookie in %v", webproxy.PrefixCookieName, rec.Result().Cookies())
	}
}

func TestServeKeepsRecentProxyPrefixesInCookie(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, `<html><head></head><body></body></html>`)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{
		Name:  webproxy.PrefixCookieName,
		Value: url.QueryEscape("/proxy/other\n/proxy/x"),
	})

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/current",
	})

	var got string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == webproxy.PrefixCookieName {
			got = cookie.Value
			break
		}
	}
	decoded, err := url.QueryUnescape(got)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != "/proxy/current\n/proxy/other\n/proxy/x" {
		t.Fatalf("prefix marker = %q", decoded)
	}
}

func TestServeWorkerQuotesPrefixSafely(t *testing.T) {
	rec := httptest.NewRecorder()
	webproxy.ServeWorker(rec, `/proxy/"x\y`)

	body := rec.Body.String()
	if !strings.Contains(body, `var P="/proxy/\"x\\y"`) {
		t.Fatalf("worker prefix not safely quoted: %s", body)
	}
}

func TestServeRewritesCookiePath(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Add("Set-Cookie", "sid=abc; Path=/; HttpOnly")
		w.Header().Add("Set-Cookie", "__Host-sec=z; Path=/; Secure")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	rec := httptest.NewRecorder()
	webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
	})
	got := rec.Result().Header.Values("Set-Cookie")
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "sid=abc; Path=/proxy/x; HttpOnly") {
		t.Fatalf("normal cookie path not scoped: %q", got)
	}
	if !strings.Contains(joined, "__Host-sec=z; Path=/; Secure") {
		t.Fatalf("__Host- cookie path must stay /: %q", got)
	}
}

func TestServeForwardsProxyContextHeaders(t *testing.T) {
	seen := make(chan http.Header, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)

	req := httptest.NewRequest(http.MethodGet, "http://gateway.local/proxy/x/app?q=1", nil)
	req.Host = "gateway.local"
	req.RemoteAddr = "192.0.2.10:51234"
	rec := httptest.NewRecorder()
	webproxy.Serve(rec, req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/app", PublicPrefix: "/proxy/x",
	})

	h := <-seen
	if got := h.Get("X-Forwarded-Host"); got != "gateway.local" {
		t.Fatalf("X-Forwarded-Host = %q", got)
	}
	if got := h.Get("X-Forwarded-Prefix"); got != "/proxy/x" {
		t.Fatalf("X-Forwarded-Prefix = %q", got)
	}
	if got := h.Get("X-Forwarded-Proto"); got != "http" {
		t.Fatalf("X-Forwarded-Proto = %q", got)
	}
	if got := h.Get("X-Forwarded-Uri"); got != "/proxy/x/app?q=1" {
		t.Fatalf("X-Forwarded-Uri = %q", got)
	}
	if got := h.Get("Forwarded"); !strings.Contains(got, `host="gateway.local"`) || !strings.Contains(got, `proto="http"`) || !strings.Contains(got, `for="192.0.2.10"`) {
		t.Fatalf("Forwarded = %q", got)
	}
}

func TestServeNormalizesStrictWebSocketUpgrade(t *testing.T) {
	var base *url.URL
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Origin"); got != base.String() {
			http.Error(w, "bad origin "+got, http.StatusForbidden)
			return
		}
		if r.Host != base.Host {
			http.Error(w, "bad host "+r.Host, http.StatusForbidden)
			return
		}
		for _, name := range []string{
			"Forwarded",
			"X-Forwarded-For",
			"X-Forwarded-Host",
			"X-Forwarded-Prefix",
			"X-Forwarded-Proto",
			"X-Forwarded-Uri",
		} {
			if got := r.Header.Get(name); got != "" {
				http.Error(w, name+" leaked", http.StatusForbidden)
				return
			}
		}
		if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			http.Error(w, "missing websocket upgrade", http.StatusBadRequest)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("hijack upstream: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = rw.Flush()
	}))
	defer upstream.Close()
	base, _ = url.Parse(upstream.URL)

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webproxy.Serve(w, r, webproxy.Options{
			Base:         base,
			Transport:    http.DefaultTransport,
			UpstreamPath: "/ws",
			PublicPrefix: "/proxy/x",
			// Default options: origin rewrite and Forwarded stripping are on.
		})
	}))
	defer front.Close()
	frontURL, _ := url.Parse(front.URL)

	conn, err := net.DialTimeout("tcp", frontURL.Host, 2*time.Second)
	if err != nil {
		t.Fatalf("dial front proxy: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = io.WriteString(conn, "GET /proxy/x/ws HTTP/1.1\r\n"+
		"Host: gateway.local\r\n"+
		"Origin: http://gateway.local\r\n"+
		"Connection: Upgrade\r\n"+
		"Upgrade: websocket\r\n"+
		"Sec-WebSocket-Version: 13\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if err != nil {
		t.Fatalf("write upgrade request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read upgrade response: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %s, want 101", resp.Status)
	}
}

// Opting out preserves the browser's Origin and the gateway's Forwarded headers.
func TestServeWebSocketOptOutPreservesContext(t *testing.T) {
	var base *url.URL
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Origin"); got != "http://gateway.local" {
			http.Error(w, "origin rewritten: "+got, http.StatusForbidden)
			return
		}
		if got := r.Header.Get("X-Forwarded-Host"); got != "gateway.local" {
			http.Error(w, "forwarded stripped: "+got, http.StatusForbidden)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Errorf("hijack upstream: %v", err)
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
		_ = rw.Flush()
	}))
	defer upstream.Close()
	base, _ = url.Parse(upstream.URL)

	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		webproxy.Serve(w, r, webproxy.Options{
			Base:         base,
			Transport:    http.DefaultTransport,
			UpstreamPath: "/ws",
			PublicPrefix: "/proxy/x",
			WebSocket: webproxy.WebSocketOptions{
				KeepBrowserOrigin:    true,
				KeepForwardedHeaders: true,
			},
		})
	}))
	defer front.Close()
	frontURL, _ := url.Parse(front.URL)

	conn, err := net.DialTimeout("tcp", frontURL.Host, 2*time.Second)
	if err != nil {
		t.Fatalf("dial front proxy: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, err = io.WriteString(conn, "GET /proxy/x/ws HTTP/1.1\r\n"+
		"Host: gateway.local\r\n"+
		"Origin: http://gateway.local\r\n"+
		"Connection: Upgrade\r\n"+
		"Upgrade: websocket\r\n"+
		"Sec-WebSocket-Version: 13\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n\r\n")
	if err != nil {
		t.Fatalf("write upgrade request: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("read upgrade response: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("status = %s, want 101", resp.Status)
	}
}

func TestServeWorkerScope(t *testing.T) {
	rec := httptest.NewRecorder()
	webproxy.ServeWorker(rec, "/proxy/x")

	if got := rec.Header().Get("Service-Worker-Allowed"); got != "/proxy/x/" {
		t.Fatalf("worker scope header = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("worker content-type = %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "/proxy/x") || !strings.Contains(body, `addEventListener("fetch"`) {
		t.Fatalf("worker body unexpected: %s", body)
	}
	// A rewritten request must carry its body, or POST/PUT lose their payload.
	if !strings.Contains(body, "init.body") || !strings.Contains(body, "r.blob()") {
		t.Fatalf("worker must forward the request body: %s", body)
	}
}

func TestServeBelievesForwardedHeadersOnlyFromTrustedPeers(t *testing.T) {
	for peer, want := range map[string]struct{ forwarded, proto string }{
		"192.0.2.10:51234": {`for="192.0.2.10"`, "http"},
		"127.0.0.1:51234":  {`for="198.51.100.7"`, "https"},
		"10.1.2.3:51234":   {`for="10.1.2.3"`, "http"},
		"broker":           {`for="198.51.100.7"`, "https"},
	} {
		seen := make(chan http.Header, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen <- r.Header.Clone()
			w.WriteHeader(http.StatusNoContent)
		}))
		base, _ := url.Parse(upstream.URL)
		req := httptest.NewRequest(http.MethodGet, "http://gateway.local/proxy/x/app", nil)
		req.RemoteAddr = peer
		req.Header.Set("X-Forwarded-For", "198.51.100.7")
		req.Header.Set("X-Forwarded-Proto", "https")
		webproxy.Serve(httptest.NewRecorder(), req, webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/app", PublicPrefix: "/proxy/x",
		})
		h := <-seen
		upstream.Close()
		if got := h.Get("Forwarded"); !strings.Contains(got, want.forwarded) {
			t.Errorf("peer %s: Forwarded = %q, want %s", peer, got, want.forwarded)
		}
		if got := h.Get("X-Forwarded-Proto"); got != want.proto {
			t.Errorf("peer %s: X-Forwarded-Proto = %q, want %s", peer, got, want.proto)
		}
	}
}

func TestServeAppendsThePeerToXForwardedFor(t *testing.T) {
	for _, tc := range []struct{ peer, prior, want string }{
		{"192.0.2.10:51234", "", "192.0.2.10"},
		{"192.0.2.10:51234", "198.51.100.7", "198.51.100.7, 192.0.2.10"},
		{"192.0.2.10:51234", "198.51.100.7, 10.0.0.9", "198.51.100.7, 10.0.0.9, 192.0.2.10"},
		{"broker", "198.51.100.7", "198.51.100.7"},
		{"broker", "", ""},
	} {
		seen := make(chan http.Header, 1)
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen <- r.Header.Clone()
			w.WriteHeader(http.StatusNoContent)
		}))
		base, _ := url.Parse(upstream.URL)
		req := httptest.NewRequest(http.MethodGet, "http://gateway.local/proxy/x/app", nil)
		req.RemoteAddr = tc.peer
		if tc.prior != "" {
			req.Header.Set("X-Forwarded-For", tc.prior)
		}
		webproxy.Serve(httptest.NewRecorder(), req, webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/app", PublicPrefix: "/proxy/x",
		})
		h := <-seen
		upstream.Close()
		if got := h.Get("X-Forwarded-For"); got != tc.want {
			t.Errorf("peer %s prior %q: X-Forwarded-For = %q, want %q", tc.peer, tc.prior, got, tc.want)
		}
	}
}

func TestServeForwardsOwnHeadersDespiteConnectionTokens(t *testing.T) {
	seen := make(chan http.Header, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer upstream.Close()
	base, _ := url.Parse(upstream.URL)
	req := httptest.NewRequest(http.MethodGet, "http://gateway.local/proxy/x/app", nil)
	req.RemoteAddr = "192.0.2.10:51234"
	req.Header.Set("Connection", "X-Forwarded-Prefix, Accept-Encoding")
	webproxy.Serve(httptest.NewRecorder(), req, webproxy.Options{
		Base: base, Transport: http.DefaultTransport, UpstreamPath: "/app", PublicPrefix: "/proxy/x",
	})
	h := <-seen
	if got := h.Get("X-Forwarded-Prefix"); got != "/proxy/x" {
		t.Errorf("X-Forwarded-Prefix = %q, want /proxy/x", got)
	}
	if got := h.Get("Accept-Encoding"); got != "identity" {
		t.Errorf("Accept-Encoding = %q, want identity", got)
	}
}

func TestServeRefusesAmbiguousRedirects(t *testing.T) {
	for _, loc := range []string{"http:/api/auth/me", "javascript:alert(1)", "/x/%2e%2e/%2e%2e/api"} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", loc)
			w.WriteHeader(http.StatusFound)
		}))
		base, _ := url.Parse(upstream.URL)
		rec := httptest.NewRecorder()
		webproxy.Serve(rec, httptest.NewRequest(http.MethodGet, "/", nil), webproxy.Options{
			Base: base, Transport: http.DefaultTransport, UpstreamPath: "/", PublicPrefix: "/proxy/x",
		})
		upstream.Close()
		if rec.Code != http.StatusBadGateway || rec.Header().Get("Location") != "" {
			t.Errorf("Location %q: got %d %q, want 502 with no Location", loc, rec.Code, rec.Header().Get("Location"))
		}
	}
}

type failingTransport struct{ err error }

func (f failingTransport) RoundTrip(*http.Request) (*http.Response, error) { return nil, f.err }

// An upstream that cannot be reached answers with its reason, as a page for a
// browser navigation and as text for a script, never an empty 502.
func TestServeExplainsAnUnreachableUpstream(t *testing.T) {
	base, _ := url.Parse("http://10.0.0.9:3000")
	cause := errors.New(`the SSH server could not open 10.0.0.9:3000: <refused>`)
	for _, tc := range []struct{ accept, contentType, want string }{
		{"text/html,application/xhtml+xml", "text/html", "could not open 10.0.0.9:3000: &lt;refused&gt;"},
		{"application/json", "text/plain", "could not open 10.0.0.9:3000: <refused>"},
	} {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept", tc.accept)
		rec := httptest.NewRecorder()
		webproxy.Serve(rec, req, webproxy.Options{
			Base: base, Transport: failingTransport{cause}, UpstreamPath: "/", PublicPrefix: "/proxy/x",
		})
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Header().Get("Content-Type"), tc.contentType) || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("accept %q: %d %q %q", tc.accept, rec.Code, rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
}
