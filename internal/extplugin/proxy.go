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

// proxySession is a session whose plugin side serves an HTTP proxy; only it
// exposes plugin.HTTPProxy, as an in-process session would.
type proxySession struct{ *grpcSession }

// ServeHTTPProxy reverse-proxies one browser request to the plugin over a
// brokered conn. Each request gets its own conn and the conn is never reused,
// so nothing the browser sends later can reach the plugin without passing the
// core's authn, authz, audit and credential stripping again.
func (s *proxySession) ServeHTTPProxy(w http.ResponseWriter, r *http.Request) {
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
			// ReverseProxy drops query parameters url.ParseQuery rejects
			// (";", bad escapes); the app expects them exactly as sent.
			pr.Out.URL.RawQuery = pr.In.URL.RawQuery
			for _, h := range []string{"X-Real-Ip", "X-Forwarded-Prefix", "X-Forwarded-Uri"} {
				pr.Out.Header.Del(h)
			}
			if ip := webproxy.ClientIP(pr.In); ip != "" {
				pr.Out.Header.Set("X-Forwarded-For", ip)
			}
			pr.Out.Header.Set("X-Forwarded-Host", webproxy.ClientHost(pr.In))
			pr.Out.Header.Set("X-Forwarded-Proto", webproxy.ClientProto(pr.In))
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
	proxy.ServeHTTP(cookieFilterWriter{w}, r)
}

// cookieFilterWriter drops gateway cookies from every header block written,
// including 1xx responses, which ModifyResponse never sees.
type cookieFilterWriter struct{ http.ResponseWriter }

func (w cookieFilterWriter) WriteHeader(code int) {
	webproxy.DropGatewaySetCookies(w.Header())
	w.ResponseWriter.WriteHeader(code)
}

func (w cookieFilterWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
