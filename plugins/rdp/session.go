package rdp

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"

	"github.com/x90skysn3k/grdp/core"
	"github.com/x90skysn3k/grdp/protocol/pdu"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Session holds the per-connection RDP dial parameters; each desktop stream
// opens its own RDP connection.
type Session struct {
	opts     rdpOptions
	verified atomic.Bool
}

// HealthCheck logs in fully the first time, so a wrong password or untrusted
// certificate fails the connection; later checks only probe reachability,
// because every RDP login starts a remote logon session.
func (s *Session) HealthCheck(ctx context.Context) error {
	if s.verified.Load() {
		conn, err := s.dial()(ctx, "tcp", s.opts.addr)
		if err != nil {
			return fmt.Errorf("%w: rdp host unreachable: %v", plugin.ErrUnavailable, err)
		}
		return conn.Close()
	}
	c, err := dialRDP(context.WithoutCancel(ctx), s.opts, rdpHandlers{})
	if err != nil {
		return err
	}
	c.Close()
	s.verified.Store(true)
	return nil
}

func (s *Session) dial() dialer {
	if s.opts.dial != nil {
		return s.opts.dial
	}
	return defaultDial
}

func (s *Session) OpenChannel(context.Context, plugin.ChannelRequest) (plugin.Channel, error) {
	return nil, plugin.ErrNotSupported
}

func (s *Session) Close() error { return nil }

// rdpSession recovers the concrete Session from rc.Session, looking through the
// core's borrowed Handle (which exposes the live session via Session()).
func rdpSession(sess plugin.Session) (*Session, error) {
	if s, ok := sess.(*Session); ok {
		return s, nil
	}
	if h, ok := sess.(interface{ Session() plugin.Session }); ok {
		if s, ok := h.Session().(*Session); ok {
			return s, nil
		}
	}
	return nil, fmt.Errorf("%w: rdp session unavailable", plugin.ErrUnavailable)
}

// desktopStream connects to the RDP host (credentials stay server-side) and
// bridges its decoded framebuffer to the browser's noVNC client as a synthetic
// RFB session.
func desktopStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	sess, err := rdpSession(rc.Session)
	if err != nil {
		return err
	}
	fb := rfb.NewFramebufferServer(client, sess.opts.width, sess.opts.height)
	upstream := make(chan error, 1)
	g, err := dialRDP(client.Context(), sess.opts, rdpHandlers{
		bitmap: func(rects []pdu.BitmapData) {
			for i := range rects {
				pushBitmap(fb, &rects[i])
			}
		},
		closed: func(e error) { trySend(upstream, e) },
	})
	if err != nil {
		return err
	}
	defer g.Close()

	served := make(chan error, 1)
	var sink rfb.InputSink = &bridge{out: g}
	if sess.opts.viewOnly {
		sink = nil
	}
	go func() { served <- fb.Serve(sink) }()

	select {
	case <-client.Context().Done():
		return nil
	case err := <-served:
		return err
	case err := <-upstream:
		if err == io.EOF {
			return nil
		}
		return err
	}
}

func pushBitmap(fb *rfb.FramebufferServer, bm *pdu.BitmapData) {
	bpp := int(bm.BitsPerPixel) / 8
	data := bm.BitmapDataStream
	if bm.IsCompress() {
		data = core.Decompress(bm.BitmapDataStream, int(bm.Width), int(bm.Height), bpp)
	}
	fb.PushBitmap(int(bm.DestLeft), int(bm.DestTop), int(bm.Width), int(bm.Height), bpp, data)
}

func trySend(ch chan error, err error) {
	select {
	case ch <- err:
	default:
	}
}
