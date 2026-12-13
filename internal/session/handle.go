package session

import (
	"context"
	"sync"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Handle is a borrowed reference to a live session. It opens tracked channels
// and keeps the session marked as recently used.
type Handle struct {
	m *Manager
	e *entry
}

// Session returns the underlying plugin session.
func (h *Handle) Session() plugin.Session {
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	return h.e.sess
}

func (h *Handle) HealthCheck(ctx context.Context) error {
	return h.Session().HealthCheck(ctx)
}

// Snapshot returns the current registry state for this borrowed session.
func (h *Handle) Snapshot() Snapshot {
	return h.e.snapshot()
}

// TrackStream pins the session while a browser stream is active. Not every
// plugin stream maps to an upstream Channel, but an open WS still means the
// session is in use and must not be reclaimed as idle.
func (h *Handle) TrackStream() func() {
	e := h.e
	e.mu.Lock()
	if e.closed || e.sess == nil {
		e.mu.Unlock()
		return func() {}
	}
	e.streams++
	e.lastUsed = h.m.now()
	e.mu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			e.mu.Lock()
			if e.streams > 0 {
				e.streams--
			}
			e.lastUsed = h.m.now()
			e.mu.Unlock()
		})
	}
}

// Attachment returns the value stored under key for this session, creating it
// with create on first use. Values live exactly as long as the session, so
// core features can keep per-session state without plugins holding it. A
// closed session gets a fresh, unshared value.
func (h *Handle) Attachment(key any, create func() any) any {
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return create()
	}
	if v, ok := e.attachments[key]; ok {
		return v
	}
	if e.attachments == nil {
		e.attachments = map[any]any{}
	}
	v := create()
	e.attachments[key] = v
	return v
}

// OpenChannel opens a tracked upstream stream, enforcing the per-session channel
// cap. The returned channel decrements the counter exactly once on Close.
func (h *Handle) OpenChannel(ctx context.Context, req plugin.ChannelRequest) (plugin.Channel, error) {
	e := h.e
	e.mu.Lock()
	if e.closed || e.sess == nil {
		e.mu.Unlock()
		return nil, ErrSessionClosed
	}
	if e.channels >= h.m.opts.MaxChannelsPerSession {
		e.mu.Unlock()
		return nil, ErrChannelLimit
	}
	e.channels++
	e.lastUsed = h.m.now()
	sess := e.sess
	e.mu.Unlock()

	ch, err := sess.OpenChannel(ctx, req)
	if err != nil {
		e.mu.Lock()
		e.channels--
		e.mu.Unlock()
		return nil, err
	}
	return wrapTrackedChannel(ch, func() {
		e.mu.Lock()
		if e.channels > 0 {
			e.channels--
		}
		e.lastUsed = h.m.now()
		e.mu.Unlock()
	}), nil
}

// Close closes this managed session through the registry so bookkeeping, leases,
// and status are updated consistently.
func (h *Handle) Close() error {
	h.m.Close(h.e.key)
	return nil
}

// trackedChannel decrements the session's channel counter once, on Close.
type trackedChannel struct {
	plugin.Channel
	once    sync.Once
	release func()
}

func (c *trackedChannel) Close() error {
	err := c.Channel.Close()
	c.once.Do(c.release)
	return err
}

type resizeChannel interface {
	Resize(int, int) error
}

type serverInitChannel interface {
	ServerInit() []byte
}

func wrapTrackedChannel(ch plugin.Channel, release func()) plugin.Channel {
	base := &trackedChannel{Channel: ch, release: release}
	resizer, canResize := ch.(resizeChannel)
	serverInit, hasServerInit := ch.(serverInitChannel)
	switch {
	case canResize && hasServerInit:
		return &trackedResizableDesktopChannel{trackedChannel: base, resizer: resizer, serverInit: serverInit}
	case canResize:
		return &trackedResizableChannel{trackedChannel: base, resizer: resizer}
	case hasServerInit:
		return &trackedDesktopChannel{trackedChannel: base, serverInit: serverInit}
	default:
		return base
	}
}

type trackedResizableChannel struct {
	*trackedChannel
	resizer resizeChannel
}

func (c *trackedResizableChannel) Resize(cols, rows int) error {
	return c.resizer.Resize(cols, rows)
}

type trackedDesktopChannel struct {
	*trackedChannel
	serverInit serverInitChannel
}

func (c *trackedDesktopChannel) ServerInit() []byte {
	return c.serverInit.ServerInit()
}

type trackedResizableDesktopChannel struct {
	*trackedChannel
	resizer    resizeChannel
	serverInit serverInitChannel
}

func (c *trackedResizableDesktopChannel) Resize(cols, rows int) error {
	return c.resizer.Resize(cols, rows)
}

func (c *trackedResizableDesktopChannel) ServerInit() []byte {
	return c.serverInit.ServerInit()
}
