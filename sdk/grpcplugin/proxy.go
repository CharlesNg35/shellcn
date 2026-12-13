package grpcplugin

import (
	"context"
	"fmt"
	"net"
	"net/http"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ServeHTTPProxy serves the session's HTTPProxy over a brokered conn: the host
// bridges the browser's hijacked connection to it, so the plugin's reverse proxy
// (incl. WebSocket upgrades) reaches its upstream through the gateway.
func (s *server) ServeHTTPProxy(_ context.Context, req *pluginv1.ProxyRequest) (*pluginv1.BrokerRef, error) {
	cs := s.conn(req.GetSessionId())
	if cs == nil {
		return nil, StatusFromError(fmt.Errorf("%w: unknown session", plugin.ErrNotFound))
	}
	proxier, ok := cs.session.(plugin.HTTPProxy)
	if !ok {
		return nil, StatusFromError(fmt.Errorf("%w: session has no HTTP proxy", plugin.ErrNotSupported))
	}
	srv := NewPipeServer(func(_ context.Context, conn net.Conn) error {
		return http.Serve(newSingleConnListener(conn), http.HandlerFunc(proxier.ServeHTTPProxy))
	})
	return &pluginv1.BrokerRef{BrokerId: ServeConn(s.broker, srv).ID}, nil
}
