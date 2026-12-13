package plugin

import (
	"context"
	"io"
	"net"
	"net/http"
)

// NetTransport exposes the upstream at the layer the protocol needs.
type NetTransport interface {
	// L4 socket/TCP protocols.
	DialContext(ctx context.Context, network, addr string) (net.Conn, error)
	// L7 clients that need an injected HTTP transport.
	HTTP() (baseURL string, rt http.RoundTripper, ok bool)
}

// ConnectConfig is the decrypted config plus core-built transport.
type ConnectConfig struct {
	ConnectionID string
	UserID       string
	ActorScope   string
	Transport    Transport
	Config       map[string]any
	Credentials  ResolvedCredentials
	Net          NetTransport
	Storage      Storage
}

// String returns a typed config value, or "" if absent/not a string.
func (c ConnectConfig) String(key string) string {
	if v, ok := c.Config[key].(string); ok {
		return v
	}
	return ""
}

// Bool returns a toggle's value, false if absent or not a boolean.
func (c ConnectConfig) Bool(key string) bool {
	v, _ := c.Config[key].(bool)
	return v
}

// BoolOr returns a toggle's value, or def when it is absent or not a boolean,
// for toggles that default to on (read-only, confirm writes).
func (c ConnectConfig) BoolOr(key string, def bool) bool {
	if v, ok := c.Config[key].(bool); ok {
		return v
	}
	return def
}

// Int returns a typed config value; JSON numbers decode to float64, handled here.
func (c ConnectConfig) Int(key string) (int, bool) {
	switch v := c.Config[key].(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	default:
		return 0, false
	}
}

// ChannelRequest opens a tracked upstream stream within a session.
type ChannelRequest struct {
	Kind   StreamKind
	Params map[string]string
}

// Channel is one tracked upstream stream.
type Channel interface {
	io.ReadWriteCloser
	Kind() StreamKind
}

// ClientStream is the browser side of a WS pipe handed to a StreamHandler.
type ClientStream interface {
	io.ReadWriteCloser
	// Context is closed when the client disconnects.
	Context() context.Context
}

// Session is a live, authenticated runtime for one connection. It holds all
// per-connection state; the Plugin struct holds none.
type Session interface {
	HealthCheck(ctx context.Context) error
	OpenChannel(ctx context.Context, req ChannelRequest) (Channel, error)
	Close() error
}

// IdleReleaser is implemented by a session that keeps authenticated upstream
// connections ready ahead of use. The core calls ReleaseIdle when its user
// signs out, loses access or has a credential changed, and the session must
// close those connections and not hand out any that were still being opened.
type IdleReleaser interface {
	ReleaseIdle()
}

// Plugin is a stateless, compiled-in protocol implementation.
type Plugin interface {
	Manifest() Manifest
	Routes() []Route
	Connect(ctx context.Context, cfg ConnectConfig) (Session, error)
}

// RouteGate is an optional Session capability: the routes this connection
// refuses outright, keyed by route ID, with the reason shown to the user (a
// read-only connection refuses its writes). The core rejects them before the
// handler runs, and panels disable the matching controls with the reason.
type RouteGate interface {
	BlockedRoutes() map[string]string
}

// HTTPProxy is an optional Session capability for browser-accessible upstreams.
type HTTPProxy interface {
	ServeHTTPProxy(w http.ResponseWriter, r *http.Request)
}
