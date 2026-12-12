package webproxy

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// gatewayCookiePrefix starts the name of every cookie the gateway sets for
// itself, with or without a __Host-/__Secure- prefix.
const gatewayCookiePrefix = "shellcn_"

const csrfHeader = "X-CSRF-Token"

// StripGatewayCookies removes the gateway's own cookies and CSRF header from h,
// so a proxied upstream never receives a replayable ShellCN session. Cookies
// named in keep survive; the upstream app's own cookies are left untouched.
func StripGatewayCookies(h http.Header, keep ...string) {
	h.Del(csrfHeader)
	lines := h.Values("Cookie")
	if len(lines) == 0 {
		return
	}
	var kept []string
	for _, line := range lines {
		for _, part := range strings.Split(line, ";") {
			pair := strings.TrimSpace(part)
			if pair == "" {
				continue
			}
			name, _, _ := strings.Cut(pair, "=")
			name = strings.TrimSpace(name)
			if isGatewayCookie(name) && !slices.Contains(keep, name) {
				continue
			}
			kept = append(kept, pair)
		}
	}
	h.Del("Cookie")
	if len(kept) > 0 {
		h.Set("Cookie", strings.Join(kept, "; "))
	}
}

func isGatewayCookie(name string) bool {
	lower := strings.ToLower(name)
	bare := strings.TrimPrefix(strings.TrimPrefix(lower, "__host-"), "__secure-")
	return strings.HasPrefix(bare, gatewayCookiePrefix)
}

// DropGatewaySetCookies removes every Set-Cookie an upstream may not send:
// gateway cookie names and nameless cookies.
func DropGatewaySetCookies(h http.Header) {
	cookies := h.Values("Set-Cookie")
	if len(cookies) == 0 {
		return
	}
	h.Del("Set-Cookie")
	for _, c := range cookies {
		if !isForbiddenUpstreamCookie(c) {
			h.Add("Set-Cookie", c)
		}
	}
}

// isForbiddenUpstreamCookie reports whether an upstream Set-Cookie must be
// dropped: gateway names, and nameless cookies, which browsers send back as a
// bare value that can read as "shellcn_session=...".
func isForbiddenUpstreamCookie(setCookie string) bool {
	pair, _, _ := strings.Cut(setCookie, ";")
	name, _, hasEq := strings.Cut(pair, "=")
	name = strings.TrimSpace(name)
	return !hasEq || name == "" || isGatewayCookie(name)
}

type prefixMarkerKey struct{}

// WithPrefixMarker hands the prefix-marker cookie value to an in-process proxy
// through the request context, so the cookie itself can be stripped before a
// request reaches any plugin.
func WithPrefixMarker(ctx context.Context, marker string) context.Context {
	return context.WithValue(ctx, prefixMarkerKey{}, marker)
}

func prefixMarkerFrom(r *http.Request) string {
	if v, ok := r.Context().Value(prefixMarkerKey{}).(string); ok {
		return v
	}
	if c, err := r.Cookie(PrefixCookieName); err == nil {
		return c.Value
	}
	return ""
}
