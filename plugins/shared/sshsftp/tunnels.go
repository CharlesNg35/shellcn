package sshsftp

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugin/webproxy"
)

// A web tunnel is the browser form of ssh -L: a saved host and port reached
// from the SSH server over a direct-tcpip channel and served on the
// connection's proxy origin. Only saved tunnels are reachable, so what the
// proxy can open is the list people with the write permission keep.
const tunnelCollection = "tunnels"

var tunnelScope = plugin.ConnectionStorage(tunnelCollection)

type webTunnel struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Scheme    string    `json:"scheme"`
	CreatedAt time.Time `json:"createdAt"`
}

func (t webTunnel) target() string { return net.JoinHostPort(t.Host, strconv.Itoa(t.Port)) }

type tunnelRequest struct {
	Name   string `json:"name" validate:"required"`
	Host   string `json:"host"`
	Port   int    `json:"port" validate:"required"`
	Scheme string `json:"scheme"`
}

// TunnelRoutes are the web tunnel routes. Creating one is a write, removing
// one destructive, and opening one privileged, since it reaches a service on
// the server's network; every request through it is audited again by the
// core's connection proxy.
func TunnelRoutes(prefix, protocol string) []plugin.Route {
	return []plugin.Route{
		{ID: prefix + ".tunnel.list", Method: plugin.MethodGet, Path: "/tunnels", Permission: protocol + ".tunnels.read", Risk: plugin.RiskSafe, AuditEvent: protocol + ".tunnel.list", Handle: tunnelList},
		{ID: prefix + ".tunnel.create", Method: plugin.MethodPost, Path: "/tunnels", Permission: protocol + ".tunnels.write", Risk: plugin.RiskWrite, AuditEvent: protocol + ".tunnel.create", Input: tunnelSchema(), Handle: tunnelCreate},
		{ID: prefix + ".tunnel.open", Method: plugin.MethodGet, Path: "/tunnels/{id}/open", Permission: protocol + ".tunnels.open", Risk: plugin.RiskPrivileged, AuditEvent: protocol + ".tunnel.open", Handle: tunnelOpen},
		{ID: prefix + ".tunnel.delete", Method: plugin.MethodDelete, Path: "/tunnels/{id}", Permission: protocol + ".tunnels.delete", Risk: plugin.RiskDestructive, AuditEvent: protocol + ".tunnel.delete", Handle: tunnelDelete},
	}
}

func tunnelSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Web tunnel", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true, Placeholder: "Grafana"},
		{
			Key: "host", Label: "Host", Type: plugin.FieldText, Default: "localhost", Placeholder: "localhost",
			Help: "Resolved on the SSH server, like the host in ssh -L. localhost is the server itself.",
		},
		{Key: "port", Label: "Port", Type: plugin.FieldNumber, Required: true, Placeholder: "3000", Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}, {Type: plugin.ValidatorMax, Value: 65535}}},
		{Key: "scheme", Label: "Protocol", Type: plugin.FieldSelect, Required: true, Default: "http", Options: []plugin.Option{
			{Label: "HTTP", Value: "http"},
			{Label: "HTTPS", Value: "https"},
		}},
	}}}}
}

// TunnelsTab lists the connection's web tunnels.
func TunnelsTab(prefix string) plugin.Panel {
	return plugin.Panel{
		Key: "tunnels", Label: "Tunnels", Icon: plugin.Lucide("waypoints"),
		Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: prefix + ".tunnel.list"},
		Config: plugin.TableConfig{
			Columns: []plugin.Column{
				{Key: "name", Label: "Name", Sortable: true, Filterable: true},
				{Key: "target", Label: "Target on the server", Filterable: true},
				{Key: "scheme", Label: "Protocol", Sortable: true},
				{Key: "createdAt", Label: "Created", Type: plugin.ColumnRelativeTime, Sortable: true},
			},
			ActionIDs:       []string{prefix + ".tunnel.create"},
			InlineActionIDs: []string{prefix + ".tunnel.open"},
			RowActionIDs:    []string{prefix + ".tunnel.delete"},
			EmptyText:       "No web tunnels. Add one to open a web app that only the server can reach, like ssh -L.",
		},
	}
}

var tunnelNoun = plugin.Noun{One: "tunnel", Other: "tunnels"}

// TunnelActions are the Tunnels tab's actions.
func TunnelActions(prefix string) []plugin.Action {
	return []plugin.Action{
		{
			ID: prefix + ".tunnel.create", Label: "New tunnel", Icon: plugin.Lucide("plus"), RouteID: prefix + ".tunnel.create",
			Noun: &tunnelNoun, Target: "${input.name}",
		},
		{
			ID: prefix + ".tunnel.open", Label: "Open", Icon: plugin.Lucide("external-link"), RouteID: prefix + ".tunnel.open", Open: plugin.OpenURL,
			Params: map[string]string{"id": "${record.id}"}, Confirm: true, Target: "${record.name}",
			ConfirmText: "Opens ${record.target}, a service on the SSH server's network, in a new tab. Every request through it is audited.",
		},
		{
			ID: prefix + ".tunnel.delete", Label: "Delete", Icon: plugin.Lucide("trash"), RouteID: prefix + ".tunnel.delete",
			Params: map[string]string{"id": "${record.id}"}, Confirm: true, Bulk: true, Noun: &tunnelNoun, Target: "${record.name}",
		},
	}
}

func tunnelList(rc *plugin.RequestContext) (any, error) {
	tunnels, err := listTunnels(rc.Ctx, rc.Storage)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(tunnels))
	for _, t := range tunnels {
		rows = append(rows, plugin.TableRow{
			"id": t.ID, "name": t.Name, "target": t.target(), "scheme": t.Scheme, "createdAt": t.CreatedAt,
		})
	}
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "name"})
}

func tunnelCreate(rc *plugin.RequestContext) (any, error) {
	if rc.Storage == nil {
		return nil, plugin.ErrNotSupported
	}
	var req tunnelRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	t := webTunnel{
		ID:        uuid.NewString(),
		Name:      strings.TrimSpace(req.Name),
		Host:      strings.TrimSpace(req.Host),
		Port:      req.Port,
		Scheme:    req.Scheme,
		CreatedAt: time.Now(),
	}
	if t.Host == "" {
		t.Host = "localhost"
	}
	if t.Scheme == "" {
		t.Scheme = "http"
	}
	if err := t.validate(); err != nil {
		return nil, err
	}
	body, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	if _, err := rc.Storage.Put(rc.Ctx, tunnelCollection, plugin.StorageItem{
		Key: t.ID, Value: body, ContentType: "application/vnd.shellcn.tunnel+json",
		Metadata: map[string]string{"name": t.Name, "target": t.target()},
	}); err != nil {
		return nil, err
	}
	auditTunnel(rc, t)
	return t, nil
}

// auditTunnel records what a tunnel reaches, so the trail still names the
// service after the tunnel is deleted.
func auditTunnel(rc *plugin.RequestContext, t webTunnel) {
	rc.AuditDetail("tunnel", t.ID)
	rc.AuditDetail("name", t.Name)
	rc.AuditDetail("target", t.Scheme+"://"+t.target())
}

func (t webTunnel) validate() error {
	var errs []plugin.FieldError
	if t.Name == "" {
		errs = append(errs, plugin.FieldError{Field: "name", Path: "name", Message: "Enter a name."})
	}
	if !validHost(t.Host) {
		errs = append(errs, plugin.FieldError{Field: "host", Path: "host", Message: "Enter a host name or IP address."})
	}
	if t.Port < 1 || t.Port > 65535 {
		errs = append(errs, plugin.FieldError{Field: "port", Path: "port", Message: "Must be between 1 and 65535."})
	}
	if t.Scheme != "http" && t.Scheme != "https" {
		errs = append(errs, plugin.FieldError{Field: "scheme", Path: "scheme", Message: "Choose HTTP or HTTPS."})
	}
	if len(errs) > 0 {
		return &plugin.ValidationError{Fields: errs}
	}
	return nil
}

// validHost accepts an IP address or a DNS host name: no port, path,
// credentials or whitespace.
func validHost(host string) bool {
	if net.ParseIP(host) != nil {
		return true
	}
	if len(host) > 253 {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(host, "."), ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		if strings.IndexFunc(label, notHostRune) >= 0 {
			return false
		}
	}
	return true
}

func notHostRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		return false
	}
	return true
}

func tunnelOpen(rc *plugin.RequestContext) (any, error) {
	t, err := getTunnel(rc.Ctx, rc.Storage, rc.Param("id"))
	if err != nil {
		return nil, err
	}
	auditTunnel(rc, t)
	return map[string]any{"url": rc.ProxyURL("tunnel", t.ID)}, nil
}

func tunnelDelete(rc *plugin.RequestContext) (any, error) {
	t, err := getTunnel(rc.Ctx, rc.Storage, rc.Param("id"))
	if err != nil {
		return nil, err
	}
	auditTunnel(rc, t)
	if err := rc.Storage.Delete(rc.Ctx, tunnelScope, t.ID); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func listTunnels(ctx context.Context, storage plugin.Storage) ([]webTunnel, error) {
	if storage == nil {
		return nil, plugin.ErrNotSupported
	}
	items, err := storage.List(ctx, tunnelScope, nil)
	if err != nil {
		return nil, err
	}
	out := make([]webTunnel, 0, len(items))
	for _, item := range items {
		var t webTunnel
		if json.Unmarshal(item.Value, &t) == nil {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func getTunnel(ctx context.Context, storage plugin.Storage, id string) (webTunnel, error) {
	if storage == nil {
		return webTunnel{}, plugin.ErrNotSupported
	}
	if id == "" {
		return webTunnel{}, fmt.Errorf("%w: tunnel id is required", plugin.ErrInvalidInput)
	}
	item, err := storage.Get(ctx, tunnelScope, id)
	if err != nil {
		return webTunnel{}, err
	}
	var t webTunnel
	if err := json.Unmarshal(item.Value, &t); err != nil {
		return webTunnel{}, fmt.Errorf("%w: tunnel %s is unreadable", plugin.ErrNotFound, id)
	}
	return t, t.validate()
}

// ServeHTTPProxy serves `/tunnel/{id}/{rest...}` from the saved tunnel's
// target, reached from the SSH server.
func (s *Session) ServeHTTPProxy(w http.ResponseWriter, r *http.Request) {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) < 2 || parts[0] != "tunnel" || parts[1] == "" {
		http.Error(w, "unsupported proxy target", http.StatusBadRequest)
		return
	}
	id := parts[1]
	prefix := fmt.Sprintf("%s/tunnel/%s", plugin.RequestProxyPrefix(r), url.PathEscape(id))
	rest := ""
	if len(parts) == 3 {
		rest = parts[2]
	}
	if rest == webproxy.SWFile {
		webproxy.ServeWorker(w, prefix)
		return
	}
	t, err := getTunnel(r.Context(), s.storage, id)
	if err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, plugin.ErrNotFound) {
			status = http.StatusNotFound
		}
		http.Error(w, "web tunnel: "+plugin.UserMessage(err), status)
		return
	}
	rawRest := ""
	if escaped := strings.SplitN(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/", 3); len(escaped) == 3 {
		rawRest = escaped[2]
	}
	webproxy.Serve(w, r, webproxy.Options{
		Base:            &url.URL{Scheme: t.Scheme, Host: t.target()},
		Transport:       s.tunnelTransport(t),
		UpstreamPath:    "/" + rest,
		UpstreamRawPath: "/" + rawRest,
		PublicPrefix:    prefix,
	})
}

// tunnelTransport returns the pooled HTTP transport for a tunnel's target,
// whose connections are direct-tcpip channels from the SSH server.
func (s *Session) tunnelTransport(t webTunnel) *http.Transport {
	key := t.Scheme + "://" + t.target()
	s.mu.Lock()
	defer s.mu.Unlock()
	if tr := s.tunnels[key]; tr != nil {
		return tr
	}
	tr := &http.Transport{
		DialContext:         func(ctx context.Context, _, _ string) (net.Conn, error) { return s.dialFromServer(ctx, t.target()) },
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 8,
		IdleConnTimeout:     90 * time.Second,
	}
	if t.Scheme == "https" {
		// The service usually serves a certificate for its own name, not the
		// address the server reaches it on; the SSH hop is the authenticated part.
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec
	}
	if s.tunnels == nil {
		s.tunnels = map[string]*http.Transport{}
	}
	s.tunnels[key] = tr
	return tr
}

// dialFromServer opens a direct-tcpip channel to addr on the primary
// connection, redialing it first when it has dropped.
func (s *Session) dialFromServer(ctx context.Context, addr string) (net.Conn, error) {
	for attempt := 0; ; attempt++ {
		s.poolMu.Lock()
		if s.closing() {
			s.poolMu.Unlock()
			return nil, errConnectionLost
		}
		primary := s.primary
		s.poolMu.Unlock()
		if !primary.alive() {
			if attempt > 0 {
				return nil, errConnectionLost
			}
			if err := s.replacePrimary(ctx, primary); err != nil {
				return nil, err
			}
			continue
		}
		conn, err := primary.client.DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, fmt.Errorf("the SSH server could not open %s: %w", addr, err)
		}
		return conn, nil
	}
}
