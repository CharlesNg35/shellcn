package extplugin

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
)

// ServeHTTPProxy reverse-proxies one browser request to the plugin over a
// brokered conn. Only a 101 the plugin actually sends turns the browser
// connection into a raw pipe; any other response is relayed through w and the
// plugin conn is closed, so no later request on the browser connection can
// reach the plugin without the core's authn, authz, audit and stripping.
func (s *grpcSession) ServeHTTPProxy(w http.ResponseWriter, r *http.Request) {
	client, broker := s.ref.get()
	ref, err := client.ServeHTTPProxy(r.Context(), &pluginv1.ProxyRequest{SessionId: s.id, Path: r.URL.Path})
	if err != nil {
		http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		return
	}
	conn, err := grpcplugin.DialConn(broker, ref.GetBrokerId())
	if err != nil {
		http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		return
	}
	serveOverConn(w, r, conn)
}

var hopHeaders = []string{"Connection", "Keep-Alive", "Proxy-Connection", "Transfer-Encoding", "Upgrade", "Te", "Trailer"}

func serveOverConn(w http.ResponseWriter, r *http.Request, conn io.ReadWriteCloser) {
	defer func() { _ = conn.Close() }()

	out := r.Clone(r.Context())
	out.RequestURI = ""
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		out.Close = true
	}
	if err := out.Write(conn); err != nil {
		http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		return
	}
	pr := bufio.NewReader(conn)
	resp, err := http.ReadResponse(pr, out)
	if err != nil {
		http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		return
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		relayResponse(w, resp)
		return
	}
	pipeUpgrade(w, resp, pr, conn)
}

func relayResponse(w http.ResponseWriter, resp *http.Response) {
	defer func() { _ = resp.Body.Close() }()
	for _, h := range hopHeaders {
		resp.Header.Del(h)
	}
	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	rc := http.NewResponseController(w)
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			_ = rc.Flush()
		}
		if err != nil {
			return
		}
	}
}

func pipeUpgrade(w http.ResponseWriter, resp *http.Response, pr *bufio.Reader, conn io.ReadWriteCloser) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "proxy requires a hijackable connection", http.StatusInternalServerError)
		return
	}
	browser, brw, err := hj.Hijack()
	if err != nil {
		return
	}
	defer func() { _ = browser.Close() }()
	if _, err := fmt.Fprintf(browser, "HTTP/1.1 101 %s\r\n", http.StatusText(http.StatusSwitchingProtocols)); err != nil {
		return
	}
	if err := resp.Header.Write(browser); err != nil {
		return
	}
	if _, err := io.WriteString(browser, "\r\n"); err != nil {
		return
	}

	// brw and pr may hold bytes read past the handshake on either side.
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(conn, brw); done <- struct{}{} }()
	go func() { _, _ = io.Copy(browser, pr); done <- struct{}{} }()
	<-done
	_ = conn.Close()
	_ = browser.Close()
	<-done
}
