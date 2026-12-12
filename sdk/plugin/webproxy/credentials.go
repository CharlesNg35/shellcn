package webproxy

import (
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
	bare := strings.TrimPrefix(strings.TrimPrefix(name, "__Host-"), "__Secure-")
	return strings.HasPrefix(strings.ToLower(bare), gatewayCookiePrefix)
}
