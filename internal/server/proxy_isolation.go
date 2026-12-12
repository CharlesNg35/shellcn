package server

import (
	"net/http"
	"strings"
)

// proxyIsolationPolicy confines a proxied upstream document, which is served
// from the ShellCN origin, to its own proxy prefix: it may load and call only
// URLs under the prefix, cannot frame, post to or open other same-origin pages
// (popups are not allowed because they would escape these limits), so its
// scripts cannot reach /api with the user's session. Images, styles and
// scripts stay unrestricted so proxied apps keep working.
func proxyIsolationPolicy(host, prefix string) string {
	src := "'none'"
	if host != "" && !strings.ContainsAny(host, " ;,'\"") {
		src = host + prefix + "/"
	}
	return strings.Join([]string{
		"sandbox allow-scripts allow-same-origin allow-forms allow-modals allow-downloads allow-pointer-lock",
		"connect-src " + src + " data: blob:",
		"frame-src " + src + " data: blob:",
		"child-src " + src + " blob:",
		"worker-src " + src + " blob:",
		"form-action " + src,
		"base-uri " + src,
		"object-src 'none'",
	}, "; ")
}

func setProxyIsolation(w http.ResponseWriter, r *http.Request, prefix string) {
	h := w.Header()
	h.Set("Content-Security-Policy", proxyIsolationPolicy(requestHost(r), prefix))
	h.Set("Cross-Origin-Opener-Policy", "same-origin")
	h.Set("Referrer-Policy", "no-referrer")
}
