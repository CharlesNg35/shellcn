package extplugin

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	goplugin "github.com/hashicorp/go-plugin"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/grpcplugin"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// AuditFunc records a stream-internal operation a plugin reported via Host.Audit.
type AuditFunc func(result plugin.AuditResult, params map[string]string, errMsg string)

// hostServer is the per-connection Host service the plugin calls back into.
// Network egress runs through the connection's transport (direct or agent) and
// audit forwards to the core, so the gateway stays the single egress + audit point.
type hostServer struct {
	pluginv1.UnimplementedHostServer
	transport plugin.NetTransport
	storage   plugin.Storage
	broker    *goplugin.GRPCBroker
	audit     AuditFunc

	connMu sync.Mutex
	conns  map[uint32]*grpcplugin.Served
}

func newHostServer(transport plugin.NetTransport, storage plugin.Storage, broker *goplugin.GRPCBroker, audit AuditFunc) *hostServer {
	return &hostServer{
		transport: transport, storage: storage, broker: broker, audit: audit,
		conns: map[uint32]*grpcplugin.Served{},
	}
}

// serveConn serves one brokered conn and tracks it until it stops, so stopping
// the Host service also stops conns the plugin is still holding.
func (h *hostServer) serveConn(srv pluginv1.ConnServer, owned ...io.Closer) uint32 {
	sv := grpcplugin.ServeConn(h.broker, srv, owned...)
	h.connMu.Lock()
	h.conns[sv.ID] = sv
	h.connMu.Unlock()
	plugin.Go("plugin conn cleanup", func() {
		<-sv.Done()
		h.connMu.Lock()
		delete(h.conns, sv.ID)
		h.connMu.Unlock()
	})
	return sv.ID
}

func (h *hostServer) stopConns() {
	h.connMu.Lock()
	conns := make([]*grpcplugin.Served, 0, len(h.conns))
	for _, sv := range h.conns {
		conns = append(conns, sv)
	}
	h.connMu.Unlock()
	for _, sv := range conns {
		sv.Stop()
	}
}

func (h *hostServer) DialTarget(ctx context.Context, req *pluginv1.DialRequest) (*pluginv1.BrokerRef, error) {
	if h.transport == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: connection has no transport", plugin.ErrUnavailable))
	}
	conn, err := h.transport.DialContext(ctx, req.GetNetwork(), req.GetAddress())
	if err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	return &pluginv1.BrokerRef{BrokerId: h.serveConn(grpcplugin.NewConnBridge(conn), conn)}, nil
}

func (h *hostServer) HTTPProxyEndpoint(context.Context, *pluginv1.SessionHandle) (*pluginv1.ProxyEndpoint, error) {
	if h.transport == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: connection has no L7 transport", plugin.ErrUnavailable))
	}
	base, _, ok := h.transport.HTTP()
	if !ok {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: connection has no L7 transport", plugin.ErrUnavailable))
	}
	return &pluginv1.ProxyEndpoint{BaseUrl: base}, nil
}

func (h *hostServer) OpenHTTPConn(context.Context, *pluginv1.SessionHandle) (*pluginv1.BrokerRef, error) {
	if h.transport == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: connection has no L7 transport", plugin.ErrUnavailable))
	}
	base, rt, ok := h.transport.HTTP()
	if !ok {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: connection has no L7 transport", plugin.ErrUnavailable))
	}
	bridge, err := grpcplugin.NewHTTPProxyBridge(base, rt)
	if err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	return &pluginv1.BrokerRef{BrokerId: h.serveConn(bridge)}, nil
}

func (h *hostServer) Audit(_ context.Context, rec *pluginv1.AuditRecord) (*pluginv1.Empty, error) {
	if h.audit != nil {
		h.audit(plugin.AuditResult(rec.GetResult()), rec.GetParams(), rec.GetError())
	}
	return &pluginv1.Empty{}, nil
}

func (h *hostServer) StorageGet(ctx context.Context, req *pluginv1.StorageGetRequest) (*pluginv1.StorageItem, error) {
	if h.storage == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: plugin storage unavailable", plugin.ErrUnavailable))
	}
	item, err := h.storage.Get(ctx, pluginStorageScope(req.GetScope()), req.GetKey())
	if err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	return wireStorageItem(item), nil
}

func (h *hostServer) StoragePut(ctx context.Context, req *pluginv1.StoragePutRequest) (*pluginv1.StorageItem, error) {
	if h.storage == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: plugin storage unavailable", plugin.ErrUnavailable))
	}
	item, err := h.storage.Put(ctx, req.GetCollection(), pluginStorageItem(req.GetItem()))
	if err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	return wireStorageItem(item), nil
}

func (h *hostServer) StorageDelete(ctx context.Context, req *pluginv1.StorageDeleteRequest) (*pluginv1.Empty, error) {
	if h.storage == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: plugin storage unavailable", plugin.ErrUnavailable))
	}
	if err := h.storage.Delete(ctx, pluginStorageScope(req.GetScope()), req.GetKey()); err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	return &pluginv1.Empty{}, nil
}

func (h *hostServer) StorageList(ctx context.Context, req *pluginv1.StorageListRequest) (*pluginv1.StorageListResponse, error) {
	if h.storage == nil {
		return nil, grpcplugin.StatusFromError(fmt.Errorf("%w: plugin storage unavailable", plugin.ErrUnavailable))
	}
	items, err := h.storage.List(ctx, pluginStorageScope(req.GetScope()), pluginStorageListFilter(req.GetFilter()))
	if err != nil {
		return nil, grpcplugin.StatusFromError(err)
	}
	out := make([]*pluginv1.StorageItem, len(items))
	for i, item := range items {
		out[i] = wireStorageItem(item)
	}
	return &pluginv1.StorageListResponse{Items: out}, nil
}

func pluginStorageScope(scope *pluginv1.StorageScope) plugin.StorageScope {
	if scope == nil {
		return plugin.StorageScope{}
	}
	return plugin.StorageScope{
		Collection: scope.GetCollection(),
		Level:      normalizeStorageScopeLevel(plugin.StorageScopeLevel(scope.GetLevel())),
	}
}

func pluginStorageListFilter(filter *pluginv1.StorageListFilter) *plugin.StorageListFilter {
	if filter == nil {
		return nil
	}
	return &plugin.StorageListFilter{
		Keys:          append([]string(nil), filter.GetKeys()...),
		KeyPrefix:     filter.GetKeyPrefix(),
		ContentType:   filter.GetContentType(),
		CreatedAfter:  unixNanoTime(filter.GetCreatedAfterUnixNano()),
		CreatedBefore: unixNanoTime(filter.GetCreatedBeforeUnixNano()),
		UpdatedAfter:  unixNanoTime(filter.GetUpdatedAfterUnixNano()),
		UpdatedBefore: unixNanoTime(filter.GetUpdatedBeforeUnixNano()),
		Limit:         int(filter.GetLimit()),
		Offset:        int(filter.GetOffset()),
	}
}

func normalizeStorageScopeLevel(level plugin.StorageScopeLevel) plugin.StorageScopeLevel {
	if level == "" {
		return plugin.StorageScopeConnection
	}
	return level
}

func pluginStorageItem(item *pluginv1.StorageItem) plugin.StorageItem {
	if item == nil {
		return plugin.StorageItem{}
	}
	return plugin.StorageItem{
		Key:         item.GetKey(),
		Value:       append([]byte(nil), item.GetValue()...),
		ContentType: item.GetContentType(),
		Metadata:    cloneStringMap(item.GetMetadata()),
		CreatedAt:   unixNanoTime(item.GetCreatedAtUnixNano()),
		UpdatedAt:   unixNanoTime(item.GetUpdatedAtUnixNano()),
	}
}

func wireStorageItem(item plugin.StorageItem) *pluginv1.StorageItem {
	return &pluginv1.StorageItem{
		Key:               item.Key,
		Value:             append([]byte(nil), item.Value...),
		ContentType:       item.ContentType,
		Metadata:          cloneStringMap(item.Metadata),
		CreatedAtUnixNano: item.CreatedAt.UnixNano(),
		UpdatedAtUnixNano: item.UpdatedAt.UnixNano(),
	}
}

func unixNanoTime(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.Unix(0, v)
}

func cloneStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
