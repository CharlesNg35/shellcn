package extplugin

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httputil"
	"sync/atomic"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

var errConnUsed = errors.New("plugin proxy conn already used")

// ServeHTTPProxy reverse-proxies one browser request to the plugin over a
// brokered conn. Each request gets its own conn and the conn is never reused,
// so nothing the browser sends later can reach the plugin without passing the
// core's authn, authz, audit and credential stripping again.
func (s *grpcSession) ServeHTTPProxy(w http.ResponseWriter, r *http.Request) {
	client, broker := s.ref.get()
	ref, err := client.ServeHTTPProxy(r.Context(), &pluginv1.ProxyRequest{SessionId: s.id, Path: r.URL.Path})
	if err != nil {
		http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		return
	}
	var dialed atomic.Bool
	serveOverConn(w, r, func(context.Context) (net.Conn, error) {
		if dialed.Swap(true) {
			return nil, errConnUsed
		}
		return grpcplugin.DialConn(broker, ref.GetBrokerId())
	})
}

// serveOverConn relays r to the plugin with the standard library reverse
// proxy, which upgrades only when the request asks for it and the plugin
// answers with a matching 101, and handles 1xx responses, hop-by-hop headers,
// trailers, flushing and cancellation when the browser goes away.
func serveOverConn(w http.ResponseWriter, r *http.Request, dial func(context.Context) (net.Conn, error)) {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			conn, err := dial(ctx)
			if err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				_ = conn.Close()
				return nil, err
			}
			return conn, nil
		},
		DisableKeepAlives:  true,
		DisableCompression: true,
	}
	defer transport.CloseIdleConnections()
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL.Scheme = "http"
			pr.Out.URL.Host = "plugin.invalid"
			pr.Out.Host = pr.In.Host
			// The plugin builds public URLs from these, as it did when it
			// received the browser's request verbatim.
			for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"} {
				if v, ok := pr.In.Header[h]; ok {
					pr.Out.Header[h] = v
				}
			}
		},
		Transport:     transport,
		FlushInterval: -1,
		ModifyResponse: func(resp *http.Response) error {
			webproxy.DropGatewaySetCookies(resp.Header)
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "plugin proxy unavailable", http.StatusBadGateway)
		},
	}
	proxy.ServeHTTP(w, r)
}
