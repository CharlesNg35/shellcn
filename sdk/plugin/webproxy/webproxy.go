// Package webproxy reverse-proxies a browser to an upstream web app and rewrites
// the response so the app works under a gateway sub-path. A plugin resolves how
// to reach the upstream and hands the request here for proxying, response
// rewriting, and the in-scope service worker.
package webproxy

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/andybalholm/brotli"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// SWFile is the in-scope service worker that re-routes the app's root-absolute
// requests (bundler chunks, dynamic imports, CSS) under the proxy prefix.
const SWFile = "__shellcn_sw.js"

// swLoadBoundMS is how long the shim waits for the page's load event before
// registering the gateway worker anyway, for pages whose load never fires.
const swLoadBoundMS = "10000"

// PrefixCookieName marks the active proxy prefix for same-origin root navigation
// recovery in the gateway fallback. The value is not secret.
const PrefixCookieName = "shellcn_webproxy_prefix"

const maxPrefixCookieEntries = 8

// IsTLSPort is a best-effort guess that a port serves TLS, by the conventional
// "443" suffix (443, 8443, 9443, …). Used only when no protocol metadata exists.
func IsTLSPort(port int) bool {
	return strings.Contains(strconv.Itoa(port), "443")
}

// WebSchemeFromName reads "http"/"https" from a port's conventional name (a
// Kubernetes/Swarm port name), reporting ok=false when it names no web protocol.
func WebSchemeFromName(name string) (scheme string, ok bool) {
	switch n := strings.ToLower(name); {
	case strings.Contains(n, "https"):
		return "https", true
	case n == "http" || n == "web" || strings.HasPrefix(n, "http"):
		return "http", true
	default:
		return "", false
	}
}

// Options describes one proxied request.
type Options struct {
	// Base is the upstream's scheme://host; Transport dials it.
	Base      *url.URL
	Transport http.RoundTripper
	// UpstreamPath/UpstreamRawPath is the path to request on the upstream.
	UpstreamPath    string
	UpstreamRawPath string
	// PublicPrefix is the gateway path the app is served under (for rewriting).
	PublicPrefix string
	// SourcePrefix is a prefix the upstream injects into the app's links and must be
	// mapped back to PublicPrefix. Empty when the app emits its own root-relative paths.
	SourcePrefix string
	// WebSocket tunes how WebSocket upgrades are forwarded (see WebSocketOptions).
	WebSocket WebSocketOptions
}

// WebSocketOptions tunes WebSocket upgrade forwarding. Both normalizations are on by
// default because they let the common upstream accept a gateway-proxied upgrade; set
// a field to opt out for an upstream that needs the original values.
type WebSocketOptions struct {
	// KeepBrowserOrigin forwards the browser's Origin unchanged instead of mapping it
	// to the upstream origin.
	KeepBrowserOrigin bool
	// KeepForwardedHeaders forwards the gateway's Forwarded/X-Forwarded-* headers
	// instead of stripping them.
	KeepForwardedHeaders bool
}

// Serve reverse-proxies r to the upstream and rewrites the response so the app's
// absolute paths, redirects, fetches, and assets resolve back under PublicPrefix.
func Serve(w http.ResponseWriter, r *http.Request, o Options) {
	prefixMarker := proxyPrefixMarker(r, o.PublicPrefix)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			req := pr.Out
			setForwardedFor(req, r)
			req.URL.Scheme = o.Base.Scheme
			req.URL.Host = o.Base.Host
			req.URL.Path = o.UpstreamPath
			req.URL.RawPath = o.UpstreamRawPath
			req.Host = o.Base.Host
			StripGatewayCookies(req.Header)
			req.Header.Set("Accept-Encoding", "identity")
			req.Header.Set("X-Forwarded-Host", ClientHost(r))
			req.Header.Set("X-Forwarded-Prefix", o.PublicPrefix)
			req.Header.Set("X-Forwarded-Proto", ClientProto(r))
			req.Header.Set("X-Forwarded-Uri", r.URL.RequestURI())
			req.Header.Set("Forwarded", forwardedHeader(r))
			applyWebSocketOptions(req, o.WebSocket)
		},
		Transport:     o.Transport,
		FlushInterval: -1,
		//nolint:bodyclose // body is read+closed in the HTML branch; otherwise the ReverseProxy owns it.
		ModifyResponse: rewriteResponse(o.Base, o.SourcePrefix, o.PublicPrefix, r.Host, prefixMarker),
		ErrorHandler:   writeUpstreamError,
	}
	proxy.ServeHTTP(w, r)
}

// setForwardedFor appends the peer to the inbound X-Forwarded-For chain; a
// peer without a host:port address (an in-process broker) adds nothing.
func setForwardedFor(out, in *http.Request) {
	chain := slices.Clone(in.Header.Values("X-Forwarded-For"))
	if ip, _, err := net.SplitHostPort(in.RemoteAddr); err == nil {
		chain = append(chain, ip)
	}
	if len(chain) > 0 {
		out.Header.Set("X-Forwarded-For", strings.Join(chain, ", "))
	}
}

const upstreamErrorPage = `<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width">
<title>Could not reach the service</title>
<style>body{font:15px/1.5 system-ui,sans-serif;max-width:40rem;margin:4rem auto;padding:0 1rem;color:#1f2937}
@media (prefers-color-scheme:dark){body{background:#0b0f19;color:#e5e7eb}}h1{font-size:1.25rem}p{word-break:break-word}</style>
</head><body><h1>Could not reach the service</h1><p>%s</p></body></html>`

// writeUpstreamError answers a failed upstream request with the reason, as a
// page when a browser navigated here, instead of an empty 502.
func writeUpstreamError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	msg := plugin.UserMessage(err)
	w.Header().Set("Cache-Control", "no-store")
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, upstreamErrorPage, html.EscapeString(msg))
		return
	}
	http.Error(w, msg, http.StatusBadGateway)
}

func applyWebSocketOptions(req *http.Request, opts WebSocketOptions) {
	if !strings.EqualFold(req.Header.Get("Upgrade"), "websocket") || req.URL == nil || req.URL.Host == "" {
		return
	}
	if !opts.KeepBrowserOrigin {
		scheme := req.URL.Scheme
		if scheme == "" {
			scheme = "http"
		}
		if req.Header.Get("Origin") != "" {
			req.Header.Set("Origin", scheme+"://"+req.URL.Host)
		}
		req.Host = req.URL.Host
	}
	if !opts.KeepForwardedHeaders {
		req.Header.Del("Forwarded")
		req.Header.Del("X-Forwarded-For")
		req.Header.Del("X-Forwarded-Host")
		req.Header.Del("X-Forwarded-Prefix")
		req.Header.Del("X-Forwarded-Proto")
		req.Header.Del("X-Forwarded-Uri")
	}
}

// URL-bearing HTML attributes whose root-relative value (incl. a bare "/") needs
// prefixing; protocol-relative "//host" is excluded.
var (
	rootRelAttr       = regexp.MustCompile(`(\s(?:href|src|action|formaction|poster)=")(/(?:[^"/][^"]*)?)"`)
	rootRelSingleAttr = regexp.MustCompile(`(\s(?:href|src|action|formaction|poster)=')(/(?:[^'/][^']*)?)'`)
	rootRelBareAttr   = regexp.MustCompile(`(\s(?:href|src|action|formaction|poster)=)(/[^ \t\r\n"'<>]*)`)
	srcsetAttr        = regexp.MustCompile(`(\ssrcset=")([^"]*)"`)
	srcsetSingleAttr  = regexp.MustCompile(`(\ssrcset=')([^']*)'`)
	refreshHeaderURL  = regexp.MustCompile(`(?i)(;\s*url=)(/[^ \t\r\n]*)`)
	metaRefresh       = regexp.MustCompile(`(?i)(content="\s*\d+\s*;\s*url=)(/[^"/][^"]*)"`)
	metaRefreshSingle = regexp.MustCompile(`(?i)(content='\s*\d+\s*;\s*url=)(/[^'/][^']*)'`)
	metaCSP           = regexp.MustCompile(`(?i)<meta[^>]+http-equiv="content-security-policy"[^>]*>`)
	cssURL            = regexp.MustCompile(`url\(\s*(['"]?)(/[^'")\s]*)(['"]?)\s*\)`)
	scriptBlock       = regexp.MustCompile(`(?is)(<script\b[^>]*>)(.*?)(</script>)`)
	jsRootDouble      = regexp.MustCompile(`"(/[^/"'<>\s][^"'<>\s]*)"`)
	jsRootSingle      = regexp.MustCompile(`'(/[^/"'<>\s][^"'<>\s]*)'`)
	jsRootBacktick    = regexp.MustCompile("`(/[^/\"'<>\\s][^`\"'<>\\s]*)`")
	importScriptsCall = regexp.MustCompile(`\bimportScripts\s*\(`)
)

var errUnsafeLocation = errors.New("webproxy: upstream redirect target is ambiguous")

// rewriteResponse maps an upstream response back under prefix: Location, Set-Cookie,
// framing/CSP headers, and HTML/CSS bodies.
func rewriteResponse(base *url.URL, sourcePrefix, prefix, publicHost, prefixMarker string) func(*http.Response) error {
	upstreamOrigin, upstreamHost := "", ""
	if base != nil {
		upstreamOrigin = base.Scheme + "://" + base.Host
		upstreamHost = base.Host
	}
	return func(resp *http.Response) error {
		if loc := resp.Header.Get("Location"); loc != "" {
			var reqURL *url.URL
			if resp.Request != nil {
				reqURL = resp.Request.URL
			}
			mapped, ok := mapLocation(loc, reqURL, prefix, publicHost, upstreamHost, sourcePrefix)
			if !ok {
				return errUnsafeLocation
			}
			resp.Header.Set("Location", mapped)
		}
		if refresh := resp.Header.Get("Refresh"); refresh != "" {
			resp.Header.Set("Refresh", rewriteRefreshHeader(refresh, prefix))
		}
		rewriteCookiePaths(resp.Header, prefix)
		markProxyPrefix(resp.Header, prefixMarker)
		// Allow embedding + the inline shim by relaxing framing/CSP.
		resp.Header.Del("Content-Security-Policy")
		resp.Header.Del("Content-Security-Policy-Report-Only")
		resp.Header.Del("X-Frame-Options")

		ct := resp.Header.Get("Content-Type")
		isHTML := strings.Contains(ct, "text/html")
		isCSS := strings.Contains(ct, "text/css")
		isSW := isServiceWorkerScriptResponse(resp)
		if !isHTML && !isCSS && !isSW {
			return nil
		}
		if isSW {
			resp.Header.Set("Cache-Control", "no-store")
			resp.Header.Set("Service-Worker-Allowed", prefix+"/")
		}
		// Upstreams may serve precompressed assets despite the identity request;
		// decode so the rewriter sees real text.
		src, ok := decodedBody(resp)
		if !ok {
			return nil
		}
		body, err := io.ReadAll(io.LimitReader(src, 16<<20))
		_ = resp.Body.Close()
		if err != nil {
			return err
		}
		out := string(body)
		if publicHost != "" {
			out = stripOrigins(out, prefix, "https://"+publicHost, "http://"+publicHost)
		}
		if isHTML {
			out = rewriteHTML(out, sourcePrefix, upstreamOrigin, prefix)
		} else if isCSS {
			out = rewriteCSS(out, upstreamOrigin, prefix)
		} else if isSW {
			out = rewriteServiceWorkerImports(out, upstreamOrigin, prefix)
		} else {
			return nil
		}
		resp.Header.Del("Content-Encoding")
		resp.Body = io.NopCloser(strings.NewReader(out))
		resp.ContentLength = int64(len(out))
		resp.Header.Set("Content-Length", strconv.Itoa(len(out)))
		return nil
	}
}

// decodedBody returns a reader over the response's decoded body, reporting ok=false
// for an encoding it cannot decode so the caller passes the response through
// unmodified instead of shipping bytes the browser would inflate back to the
// un-rewritten original. The decoder needs no close; the caller closes resp.Body.
func decodedBody(resp *http.Response) (io.Reader, bool) {
	switch strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Encoding"))) {
	case "", "identity":
		return resp.Body, true
	case "gzip", "x-gzip":
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, false
		}
		return gz, true
	case "br":
		return brotli.NewReader(resp.Body), true
	default:
		return nil, false
	}
}

// isServiceWorkerScriptResponse identifies the browser's top-level worker fetch.
func isServiceWorkerScriptResponse(resp *http.Response) bool {
	return resp.Request != nil && strings.EqualFold(resp.Request.Header.Get("Service-Worker"), "script")
}

// mapLocation rewrites a redirect Location to stay under prefix. It maps targets on
// the app itself (root-relative, upstream/public host, or protocol-relative) and
// leaves external redirects untouched; idempotent if already prefixed.
// mapLocation maps a redirect target under prefix. A target on the public or
// upstream host is confined to the prefix; another host is left alone. The
// target is read the way a browser reads it (tabs and newlines dropped, "\\"
// as "/"), and anything that cannot be read unambiguously is refused.
func mapLocation(loc string, reqURL *url.URL, prefix, publicHost, upstreamHost, sourcePrefix string) (string, bool) {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '\t', '\r', '\n':
			return -1
		case '\\':
			return '/'
		}
		return r
	}, strings.Trim(loc, "\x00\x01\x02\x03\x04\x05\x06\x07\x08\x0b\x0c\x0e\x0f\x10\x11\x12\x13\x14\x15\x16\x17\x18\x19\x1a\x1b\x1c\x1d\x1e\x1f "))
	if clean == "" {
		return "", loc == ""
	}
	u, err := url.Parse(clean)
	if err != nil || u.Opaque != "" || u.User != nil {
		return "", false
	}
	switch {
	case u.Scheme != "" && u.Scheme != "http" && u.Scheme != "https":
		return "", false
	case u.Scheme != "" && u.Host == "":
		return "", false
	case u.Host != "":
		if !sameHost(u.Host, publicHost, u.Scheme) && !sameHost(u.Host, upstreamHost, u.Scheme) {
			return clean, true
		}
	case !strings.HasPrefix(u.Path, "/"):
		if reqURL == nil {
			return "", false
		}
		u = reqURL.ResolveReference(u)
	}
	u = (&url.URL{Path: "/"}).ResolveReference(&url.URL{Path: u.Path, RawPath: u.RawPath, RawQuery: u.RawQuery, Fragment: u.Fragment, RawFragment: u.RawFragment})
	if hasDotSegment(u.Path) {
		return "", false
	}
	if sourcePrefix != "" && (u.Path == sourcePrefix || strings.HasPrefix(u.Path, strings.TrimSuffix(sourcePrefix, "/")+"/")) {
		u.Path = strings.TrimPrefix(u.Path, strings.TrimSuffix(sourcePrefix, "/"))
		u.RawPath = ""
		if u.Path == "" {
			u.Path = prefix
			return u.String(), true
		}
	}
	if u.Path == prefix || strings.HasPrefix(u.Path, prefix+"/") {
		return u.String(), true
	}
	u.Path = prefix + u.Path
	u.RawPath = ""
	return u.String(), true
}

func hasDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." {
			return true
		}
	}
	return false
}

// sameHost compares hosts the way browsers compare origins, so an explicit
// default port is the same host.
func sameHost(a, b, scheme string) bool {
	if b == "" {
		return false
	}
	return strings.EqualFold(withoutDefaultPort(a, scheme), withoutDefaultPort(b, scheme))
}

func withoutDefaultPort(host, scheme string) string {
	h, port, err := net.SplitHostPort(host)
	if err != nil {
		return host
	}
	if (port == "80" && scheme != "https") || (port == "443" && scheme != "http") {
		return h
	}
	return host
}

// stripOrigins maps each origin to prefix, skipping occurrences already followed by
// prefix so it never double-prefixes.
func stripOrigins(s, prefix string, origins ...string) string {
	for _, origin := range origins {
		if origin == "" || !strings.Contains(s, origin) {
			continue
		}
		var b strings.Builder
		rest := s
		for {
			i := strings.Index(rest, origin)
			if i < 0 {
				b.WriteString(rest)
				break
			}
			b.WriteString(rest[:i])
			rest = rest[i+len(origin):]
			if !strings.HasPrefix(rest, prefix) {
				b.WriteString(prefix)
			}
		}
		s = b.String()
	}
	return s
}

// rewriteHTML prefixes the app's URLs and injects the runtime shim. No <base> is
// added: relative URLs resolve naturally against the current path, so forms and
// fragments behave as un-proxied.
func rewriteHTML(html, sourcePrefix, upstreamOrigin, prefix string) string {
	if sourcePrefix != "" {
		html = strings.ReplaceAll(html, sourcePrefix, prefix)
	}
	if upstreamOrigin != "" {
		html = strings.ReplaceAll(html, upstreamOrigin, prefix)
	}
	html = metaCSP.ReplaceAllString(html, "")
	html = rootRelAttr.ReplaceAllStringFunc(html, func(m string) string {
		g := rootRelAttr.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix) + `"`
	})
	html = rootRelSingleAttr.ReplaceAllStringFunc(html, func(m string) string {
		g := rootRelSingleAttr.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix) + `'`
	})
	html = rootRelBareAttr.ReplaceAllStringFunc(html, func(m string) string {
		g := rootRelBareAttr.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix)
	})
	html = srcsetAttr.ReplaceAllStringFunc(html, func(m string) string {
		g := srcsetAttr.FindStringSubmatch(m)
		return g[1] + rewriteSrcset(g[2], prefix) + `"`
	})
	html = srcsetSingleAttr.ReplaceAllStringFunc(html, func(m string) string {
		g := srcsetSingleAttr.FindStringSubmatch(m)
		return g[1] + rewriteSrcset(g[2], prefix) + `'`
	})
	html = metaRefresh.ReplaceAllStringFunc(html, func(m string) string {
		g := metaRefresh.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix) + `"`
	})
	html = metaRefreshSingle.ReplaceAllStringFunc(html, func(m string) string {
		g := metaRefreshSingle.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix) + `'`
	})
	html = rewriteInlineCSS(html, prefix)
	html = rewriteInlineJS(html, prefix)
	// The PWA manifest is fetched without credentials by default, which the
	// authenticated proxy rejects; ask the browser to send them.
	html = strings.ReplaceAll(html, `rel="manifest"`, `rel="manifest" crossorigin="use-credentials"`)
	return injectShim(html, prefix)
}

// prefixRootRel prefixes a not-yet-prefixed root-relative URL (incl. bare "/").
func prefixRootRel(u, prefix string) string {
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.HasPrefix(u, prefix) {
		return prefix + u
	}
	return u
}

// rewriteSrcset prefixes each candidate URL in a srcset value (`url 1x, url 2x`).
func rewriteSrcset(srcset, prefix string) string {
	parts := strings.Split(srcset, ",")
	for i, part := range parts {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		fields[0] = prefixRootRel(fields[0], prefix)
		parts[i] = strings.Join(fields, " ")
	}
	return strings.Join(parts, ", ")
}

var styleBlock = regexp.MustCompile(`(?is)(<style[^>]*>)(.*?)(</style>)`)

// rewriteInlineCSS prefixes url() targets inside <style> blocks.
func rewriteInlineCSS(html, prefix string) string {
	return styleBlock.ReplaceAllStringFunc(html, func(m string) string {
		g := styleBlock.FindStringSubmatch(m)
		return g[1] + rewriteCSS(g[2], "", prefix) + g[3]
	})
}

// rewriteCSS prefixes root-relative url() targets in a stylesheet and maps any
// absolute upstream-origin ones back under prefix.
func rewriteCSS(css, upstreamOrigin, prefix string) string {
	if upstreamOrigin != "" {
		css = strings.ReplaceAll(css, upstreamOrigin, prefix)
	}
	return cssURL.ReplaceAllStringFunc(css, func(m string) string {
		g := cssURL.FindStringSubmatch(m)
		return "url(" + g[1] + prefixRootRel(g[2], prefix) + g[3] + ")"
	})
}

func rewriteInlineJS(html, prefix string) string {
	return scriptBlock.ReplaceAllStringFunc(html, func(m string) string {
		g := scriptBlock.FindStringSubmatch(m)
		return g[1] + rewriteJSRootStrings(g[2], prefix) + g[3]
	})
}

func rewriteServiceWorkerImports(js, upstreamOrigin, prefix string) string {
	// Preserve importless workers, including module-style workers.
	if !strings.Contains(js, "importScripts") {
		return js
	}
	return serviceWorkerShim(prefix) + rewriteImportScripts(js, upstreamOrigin, prefix)
}

// serviceWorkerShim keeps worker-built root URLs under the proxy prefix.
func serviceWorkerShim(prefix string) string {
	return `(function(){var p=` + jsString(prefix) + `;function fix(u){if(typeof u!=="string")return u;if(u.charAt(0)==="/"&&u.charAt(1)!=="/"&&u.indexOf(p)!==0)return p+u;var o=self.location&&self.location.origin;if(o&&u.indexOf(o+"/")===0&&u.slice(o.length).indexOf(p)!==0)return o+p+u.slice(o.length);return u;}
var oi=self.importScripts;if(oi){var wi=function(){return oi.apply(self,[].map.call(arguments,fix));};try{self.importScripts=wi;}catch(e){}try{Object.defineProperty(self,"importScripts",{configurable:true,value:wi});}catch(e){}}
var of=self.fetch;if(of){var wf=function(i,o){try{if(typeof i==="string")i=fix(i);else if(i&&i.url)i=new Request(fix(i.url),i);}catch(e){}return of.call(self,i,o);};try{self.fetch=wf;}catch(e){}}
})();
`
}

func rewriteJSRootStrings(js, prefix string) string {
	js = jsRootDouble.ReplaceAllStringFunc(js, func(m string) string {
		g := jsRootDouble.FindStringSubmatch(m)
		return `"` + prefixRootRel(g[1], prefix) + `"`
	})
	js = jsRootSingle.ReplaceAllStringFunc(js, func(m string) string {
		g := jsRootSingle.FindStringSubmatch(m)
		return `'` + prefixRootRel(g[1], prefix) + `'`
	})
	return jsRootBacktick.ReplaceAllStringFunc(js, func(m string) string {
		g := jsRootBacktick.FindStringSubmatch(m)
		return "`" + prefixRootRel(g[1], prefix) + "`"
	})
}

func rewriteImportScripts(js, upstreamOrigin, prefix string) string {
	var b strings.Builder
	rest := js
	for {
		loc := importScriptsCall.FindStringIndex(rest)
		if loc == nil {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:loc[0]])
		rest = rest[loc[0]:]
		end := strings.IndexByte(rest, ')')
		if end < 0 {
			b.WriteString(rest)
			break
		}
		call := rest[:end+1]
		if upstreamOrigin != "" {
			call = strings.ReplaceAll(call, upstreamOrigin, prefix)
		}
		b.WriteString(rewriteJSRootStrings(call, prefix))
		rest = rest[end+1:]
	}
	return b.String()
}

func rewriteRefreshHeader(refresh, prefix string) string {
	return refreshHeaderURL.ReplaceAllStringFunc(refresh, func(m string) string {
		g := refreshHeaderURL.FindStringSubmatch(m)
		return g[1] + prefixRootRel(g[2], prefix)
	})
}

func proxyPrefixMarker(r *http.Request, prefix string) string {
	prefixes := []string{prefix}
	if marker := prefixMarkerFrom(r); marker != "" {
		for _, existing := range parsePrefixMarker(marker) {
			if existing != prefix {
				prefixes = append(prefixes, existing)
			}
			if len(prefixes) >= maxPrefixCookieEntries {
				break
			}
		}
	}
	return url.QueryEscape(strings.Join(prefixes, "\n"))
}

func parsePrefixMarker(value string) []string {
	decoded, err := url.QueryUnescape(value)
	if err != nil {
		return nil
	}
	parts := strings.Split(decoded, "\n")
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, part := range parts {
		prefix := strings.TrimSpace(part)
		if !validPrefixMarker(prefix) {
			continue
		}
		if _, ok := seen[prefix]; ok {
			continue
		}
		seen[prefix] = struct{}{}
		out = append(out, prefix)
	}
	return out
}

func validPrefixMarker(prefix string) bool {
	if !strings.HasPrefix(prefix, "/") || strings.HasPrefix(prefix, "//") || strings.ContainsAny(prefix, "\r\n\t") {
		return false
	}
	u, err := url.Parse(prefix)
	return err == nil && !u.IsAbs() && u.Host == "" && u.RawQuery == "" && u.Fragment == ""
}

func markProxyPrefix(h http.Header, marker string) {
	if marker == "" {
		return
	}
	h.Add("Set-Cookie", (&http.Cookie{
		Name:     PrefixCookieName,
		Value:    marker,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}).String())
}

func rewriteCookiePaths(h http.Header, prefix string) {
	cookies := h.Values("Set-Cookie")
	if len(cookies) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, c := range cookies {
		if isForbiddenUpstreamCookie(c) {
			continue
		}
		h.Add("Set-Cookie", rewriteCookiePath(c, prefix))
	}
}

// rewriteCookiePath scopes a cookie to the prefix and drops any upstream Domain. A
// __Host- cookie is left as-is: its spec requires Path=/, so narrowing it would void
// the cookie.
func rewriteCookiePath(cookie, prefix string) string {
	if name := strings.TrimSpace(strings.SplitN(cookie, "=", 2)[0]); strings.HasPrefix(name, "__Host-") {
		return cookie
	}
	parts := strings.Split(cookie, ";")
	kept := parts[:0]
	hasPath := false
	for _, p := range parts {
		key, _, _ := strings.Cut(strings.TrimSpace(p), "=")
		switch {
		case strings.EqualFold(key, "Domain"):
			// An upstream Domain is rejected by the browser on the gateway host.
			continue
		case strings.EqualFold(key, "Path"):
			kept = append(kept, " Path="+prefix)
			hasPath = true
		default:
			kept = append(kept, p)
		}
	}
	if !hasPath {
		kept = append(kept, " Path="+prefix)
	}
	return strings.Join(kept, ";")
}

// injectShim inserts a script that keeps the app's runtime requests and navigations
// under the prefix — fetch/XHR, WebSocket/EventSource/Worker, history, location
// (assign/replace/href), assets, and form actions — plus the in-scope service
// worker.
func injectShim(html, prefix string) string {
	shim := `<script>(function(){var p=` + jsString(prefix) + `;
function fix(u){if(typeof u!=="string")return u;if(u.charAt(0)==="/"&&u.charAt(1)!=="/"&&u.indexOf(p)!==0)return p+u;var o=location.origin;if(u.indexOf(o+"/")===0&&u.slice(o.length).indexOf(p)!==0)return o+p+u.slice(o.length);var wo=(location.protocol==="https:"?"wss://":"ws://")+location.host;if(u.indexOf(wo+"/")===0&&u.slice(wo.length).indexOf(p)!==0)return wo+p+u.slice(wo.length);return u;}
function fixu(u){if(typeof u==="string")return fix(u);if(u&&typeof u.href==="string"){var h=fix(u.href);if(h!==u.href)return h;}return u;}
var of=window.fetch;if(of){window.fetch=function(i,o){try{if(typeof i==="string")i=fix(i);else if(i&&i.url)i=new Request(fix(i.url),i);}catch(e){}return of.call(this,i,o);};}
var ox=XMLHttpRequest.prototype.open;XMLHttpRequest.prototype.open=function(m,u){return ox.apply(this,[m,fix(u)].concat([].slice.call(arguments,2)));};
var owo=window.open;if(owo)window.open=function(u,n,f){return owo.call(window,typeof u==="string"?fix(u):u,n,f);};
function wrap(C){if(!C)return C;function W(){var a=[].slice.call(arguments);if(a.length)a[0]=fixu(a[0]);return new (Function.prototype.bind.apply(C,[null].concat(a)))();}W.prototype=C.prototype;["CONNECTING","OPEN","CLOSING","CLOSED"].forEach(function(k){if(k in C)W[k]=C[k];});return W;}
try{window.WebSocket=wrap(window.WebSocket);window.EventSource=wrap(window.EventSource);window.Worker=wrap(window.Worker);}catch(e){}
function patch(proto,prop){var d=Object.getOwnPropertyDescriptor(proto,prop);if(d&&d.set)Object.defineProperty(proto,prop,{configurable:true,enumerable:d.enumerable,get:function(){return d.get.call(this);},set:function(v){d.set.call(this,fix(v));}});}
try{patch(HTMLScriptElement.prototype,"src");patch(HTMLLinkElement.prototype,"href");patch(HTMLImageElement.prototype,"src");patch(HTMLAnchorElement.prototype,"href");}catch(e){}
var sa=Element.prototype.setAttribute;Element.prototype.setAttribute=function(n,v){return sa.call(this,n,(typeof v==="string"&&/^(src|href|action|formaction|poster)$/i.test(n))?fix(v):v);};
["pushState","replaceState"].forEach(function(m){var o=history[m];if(o)history[m]=function(s,t,u){return o.call(this,s,t,typeof u==="string"?fix(u):u);};});
["assign","replace"].forEach(function(m){var o=location[m];if(o)try{location[m]=function(u){return o.call(location,fix(u));};}catch(e){}});
try{var lh=Object.getOwnPropertyDescriptor(Location.prototype,"href");if(lh&&lh.set)Object.defineProperty(location,"href",{configurable:true,get:function(){return lh.get.call(location);},set:function(v){lh.set.call(location,fix(v));}});}catch(e){}
document.addEventListener("click",function(e){var t=e.target;var a=t&&t.closest?t.closest("a[href],area[href]"):null;if(!a)return;var raw=a.getAttribute("href");if(!raw)return;var g=fix(raw);if(g!==raw)a.setAttribute("href",g);},true);
document.addEventListener("submit",function(e){var f=e.target;if(!f||f.tagName!=="FORM")return;var raw=f.getAttribute("action");if(!raw)return;var g=fix(raw);if(g!==raw)f.setAttribute("action",g);},true);
var appsw=false;
try{if(navigator.serviceWorker&&navigator.serviceWorker.register){try{var swc=navigator.serviceWorker;var oswr=swc.register.bind(swc);var swr=function(u,o){try{if(String(u&&u.href||u).indexOf("` + SWFile + `")<0)appsw=true;u=fixu(u);if(o&&typeof o.scope==="string"){var n={};for(var k in o)n[k]=o[k];n.scope=fix(o.scope);o=n;}else if(o&&o.scope&&typeof o.scope.href==="string"){var n2={};for(var k2 in o)n2[k2]=o[k2];n2.scope=fixu(o.scope);o=n2;}}catch(e){}return oswr(u,o);};try{swc.register=swr;}catch(e){}try{Object.defineProperty(swc,"register",{configurable:true,value:swr});}catch(e){}}catch(e){}}}catch(e){}
try{if(navigator.serviceWorker){var gsw=p+"/` + SWFile + `";var gated=false;var gate=function(){if(gated||appsw)return;gated=true;navigator.serviceWorker.getRegistration(p+"/").then(function(r){var w=r&&(r.active||r.waiting||r.installing);if(appsw||(w&&w.scriptURL.indexOf(gsw)<0))return;return navigator.serviceWorker.register(gsw).then(function(){if(appsw||navigator.serviceWorker.controller)return;var k="scnsw:"+p;if(!sessionStorage.getItem(k)){sessionStorage.setItem(k,"1");navigator.serviceWorker.ready.then(function(){if(!appsw)location.reload();});}});}).catch(function(){});};var later=function(){setTimeout(gate,0);};if(document.readyState==="complete")later();else{window.addEventListener("load",later);setTimeout(gate,` + swLoadBoundMS + `);}}}catch(e){}
})();</script>`
	if i := headInsertIndex(html); i >= 0 {
		return html[:i] + shim + html[i:]
	}
	return shim + html
}

// headInsertIndex returns the index just after the opening <head ...> tag.
func headInsertIndex(html string) int {
	lower := strings.ToLower(html)
	i := strings.Index(lower, "<head")
	if i < 0 {
		return -1
	}
	if end := strings.IndexByte(lower[i:], '>'); end >= 0 {
		return i + end + 1
	}
	return -1
}

func jsString(s string) string { return strconv.Quote(s) }

func forwardedHeader(r *http.Request) string {
	parts := []string{"host=" + quoteForwardedValue(ClientHost(r)), "proto=" + quoteForwardedValue(ClientProto(r))}
	if ip := ClientIP(r); ip != "" {
		parts = append(parts, "for="+quoteForwardedValue(ip))
	}
	return strings.Join(parts, ";")
}

func quoteForwardedValue(v string) string {
	return strconv.Quote(strings.ReplaceAll(v, `"`, ""))
}

// ServeWorker returns the service worker. Served from under the prefix, its
// default scope is the proxy path, so it controls the app's page and rewrites any
// root-absolute request it makes back under the prefix.
func ServeWorker(w http.ResponseWriter, prefix string) {
	w.Header().Set("Content-Type", "text/javascript")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Service-Worker-Allowed", prefix+"/")
	_, _ = io.WriteString(w, `var P=`+jsString(prefix)+`;
self.addEventListener("install",function(){self.skipWaiting();});
self.addEventListener("activate",function(e){e.waitUntil(self.clients.claim());});
self.addEventListener("fetch",function(e){var u;try{u=new URL(e.request.url);}catch(_){return;}
if(u.origin===self.location.origin&&u.pathname.charAt(0)==="/"&&u.pathname.indexOf(P+"/")!==0){
u.pathname=P+u.pathname;
e.respondWith((async function(){var r=e.request;var init={method:r.method,headers:r.headers,credentials:"include"};if(r.method!=="GET"&&r.method!=="HEAD"){init.body=await r.blob();}return fetch(u.href,init);})());}});`)
}
