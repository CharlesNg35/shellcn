// Package extplugin adapts an out-of-process plugin subprocess to plugin.Plugin
// so the registry, projection, and route wrapper treat it like a built-in.
package extplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/url"
	"slices"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type grpcPlugin struct {
	ref      *clientRef
	audit    AuditFunc
	manifest plugin.Manifest
	routes   []plugin.Route
}

// pluginInfo is what a subprocess declares about itself at load time.
type pluginInfo struct {
	manifest     plugin.Manifest
	routes       []plugin.Route
	capabilities *pluginv1.Capabilities
}

// New fetches and reconstructs the manifest once, binding each route to a gRPC
// shim that forwards to the subprocess.
func New(ctx context.Context, client pluginv1.PluginClient) (plugin.Plugin, error) {
	return newPlugin(ctx, &clientRef{client: client}, nil)
}

func newPlugin(ctx context.Context, ref *clientRef, audit AuditFunc) (plugin.Plugin, error) {
	info, err := fetchInfo(ctx, ref)
	if err != nil {
		return nil, err
	}
	g := &grpcPlugin{ref: ref, audit: audit, manifest: info.manifest, routes: info.routes}
	for i := range g.routes {
		g.bind(&g.routes[i])
	}
	return withCapabilities(g, info.capabilities), nil
}

func fetchInfo(ctx context.Context, ref *clientRef) (pluginInfo, error) {
	client, _ := ref.get()
	resp, err := client.GetManifest(ctx, &pluginv1.Empty{})
	if err != nil {
		return pluginInfo{}, grpcplugin.ErrorFromStatus(err)
	}
	manifest, routes, err := grpcplugin.DecodeManifest(resp.GetJson())
	if err != nil {
		return pluginInfo{}, err
	}
	return pluginInfo{manifest: manifest, routes: routes, capabilities: resp.GetCapabilities()}, nil
}

func (g *grpcPlugin) Manifest() plugin.Manifest { return g.manifest }
func (g *grpcPlugin) Routes() []plugin.Route    { return g.routes }

func (g *grpcPlugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	config, err := json.Marshal(cfg.Config)
	if err != nil {
		return nil, err
	}
	client, broker := g.ref.get()
	req := &pluginv1.ConnectRequest{
		ConnectionId: cfg.ConnectionID,
		UserId:       cfg.UserID,
		ActorScope:   cfg.ActorScope,
		Transport:    string(cfg.Transport),
		ConfigJson:   config,
	}
	host := g.serveHost(broker, cfg.Net, cfg.Storage)
	req.HostBrokerId = host.id
	resp, err := client.Connect(ctx, req)
	if err != nil {
		host.stop()
		return nil, grpcplugin.ErrorFromStatus(err)
	}
	sess := &grpcSession{id: resp.GetSessionId(), ref: g.ref, host: host}
	if resp.GetHttpProxy() {
		return &proxySession{sess}, nil
	}
	return sess, nil
}

// serveHost serves a Host service backed by the core's transport and storage
// so the plugin reaches its target through the gateway, not on its own. The
// service and the conns dialled through it live until stop; its id is 0 when
// there is nothing to serve.
func (g *grpcPlugin) serveHost(broker *goplugin.GRPCBroker, net plugin.NetTransport, storage plugin.Storage) *hostService {
	if broker == nil || (net == nil && storage == nil) {
		return &hostService{}
	}
	host := newHostServer(net, storage, broker, g.audit)
	served := grpcplugin.Serve(broker, func(s *grpc.Server) { pluginv1.RegisterHostServer(s, host) })
	return &hostService{id: served.ID, served: served, host: host}
}

// hostService is one brokered Host service and the conns served through it.
type hostService struct {
	id     uint32
	served *grpcplugin.Served
	host   *hostServer
}

func (h *hostService) stop() {
	if h.served == nil {
		return
	}
	h.served.Stop()
	h.host.stopConns()
}

func (g *grpcPlugin) bind(r *plugin.Route) {
	routeID := r.ID
	if r.IsStream() {
		r.Stream = func(rc *plugin.RequestContext, client plugin.ClientStream) error {
			return g.stream(rc, client, routeID)
		}
		return
	}
	r.Handle = func(rc *plugin.RequestContext) (any, error) {
		return g.invoke(rc, routeID)
	}
}

// sessionOf unwraps the request session to this plugin's grpcSession. rc.Session
// is usually the core's borrowed session Handle, which exposes the live session
// via Session() — the same unwrap convention built-in plugins use.
func sessionOf(sess plugin.Session) (*grpcSession, bool) {
	if h, ok := sess.(interface{ Session() plugin.Session }); ok {
		sess = h.Session()
	}
	switch s := sess.(type) {
	case *grpcSession:
		return s, true
	case *proxySession:
		return s.grpcSession, true
	}
	return nil, false
}

func (g *grpcPlugin) invoke(rc *plugin.RequestContext, routeID string) (any, error) {
	sess, ok := sessionOf(rc.Session)
	if !ok {
		return nil, fmt.Errorf("%w: request session does not belong to this external plugin", plugin.ErrUnavailable)
	}
	client, _ := g.ref.get()
	resp, err := client.Invoke(rc.Ctx, &pluginv1.InvokeRequest{
		SessionId:   sess.id,
		RouteId:     routeID,
		Params:      rc.Params(),
		Query:       flattenQuery(rc.Query()),
		Body:        rc.Body(),
		User:        wireUser(rc.User),
		ProxyPrefix: rc.ProxyPrefix(),
	})
	if err != nil {
		keepAuditDetail(rc, grpcplugin.AuditDetailFromStatus(err))
		return nil, grpcplugin.ErrorFromStatus(err)
	}
	keepAuditDetail(rc, resp.GetAuditDetail())
	if dl := resp.GetDownload(); dl != nil {
		return decodeDownload(dl), nil
	}
	if len(resp.GetResultJson()) == 0 {
		return nil, nil
	}
	var result any
	if err := json.Unmarshal(resp.GetResultJson(), &result); err != nil {
		return nil, err
	}
	return result, nil
}

// keepAuditDetail hands an external route's audit detail to the core's own
// audit event. AuditDetail cleans and caps it again: the plugin is not trusted
// to have done so. Keys go in sorted order so the cap keeps the same ones.
func keepAuditDetail(rc *plugin.RequestContext, detail map[string]string) {
	for _, k := range slices.Sorted(maps.Keys(detail)) {
		rc.AuditDetail(k, detail[k])
	}
}

func decodeDownload(dl *pluginv1.DownloadResponse) *plugin.Download {
	modTime := time.Time{}
	if dl.GetModTimeUnixNano() != 0 {
		modTime = time.Unix(0, dl.GetModTimeUnixNano())
	}
	size := dl.GetSize()
	if size < 0 {
		size = int64(len(dl.GetBody()))
	}
	return &plugin.Download{
		Name:    dl.GetName(),
		MIME:    dl.GetMime(),
		Size:    size,
		ModTime: modTime,
		Inline:  dl.GetInline(),
		Body:    io.NopCloser(bytes.NewReader(dl.GetBody())),
	}
}

func wireUser(u plugin.User) *pluginv1.ActingUser {
	return &pluginv1.ActingUser{Id: u.ID, Username: u.Username, DisplayName: u.DisplayName, Roles: u.Roles}
}

func flattenQuery(q url.Values) map[string]string {
	if len(q) == 0 {
		return nil
	}
	out := make(map[string]string, len(q))
	for k := range q {
		out[k] = q.Get(k)
	}
	return out
}
