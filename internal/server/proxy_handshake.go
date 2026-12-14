package server

import (
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"net/http"
	"strings"
)

//go:embed proxy_handshake.js
var proxyHandshakeScript string

var proxyHandshakePage = `<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Opening app</title>
<p id="note" style="font: 14px system-ui, sans-serif; margin: 2rem; color: #64748b">Opening the app…</p>
<script nonce="{{nonce}}">` + proxyHandshakeScript + `</script>
</html>
`

func writeProxyHandshakePage(w http.ResponseWriter) {
	var raw [18]byte
	_, _ = rand.Read(raw[:])
	nonce := base64.StdEncoding.EncodeToString(raw[:])
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'nonce-"+nonce+"'; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(strings.Replace(proxyHandshakePage, "{{nonce}}", nonce, 1)))
}
