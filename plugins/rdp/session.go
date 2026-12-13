package rdp

import (
	"context"
	"fmt"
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
			return fmt.Errorf("%w: rdp host unreachable: %w", plugin.ErrUnavailable, err)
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
	return plugin.SessionAs[*Session](sess, fmt.Errorf("%w: rdp session unavailable", plugin.ErrUnavailable))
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
	d := newDesktop(client.Context(), sess.opts, fb, dialClient)
	d.onRedial = func(width, height int, err error) { auditResize(rc, sess.opts, width, height, err) }
	err = d.start()
	auditLogon(rc, sess.opts, err)
	if err != nil {
		return err
	}
	defer d.close()

	var sink rfb.InputSink = desktopSink{bridge: &bridge{out: d, unicodeText: sess.opts.unicodeText}, desktop: d}
	if sess.opts.viewOnly {
		sink = nil
	}
	served := plugin.GoErr("rdp framebuffer", func() error { return fb.Serve(sink) })
	return d.wait(served)
}

// auditResize records a resize logon: the target logs each one, so the
// gateway's audit does too.
func auditResize(rc *plugin.RequestContext, o rdpOptions, width, height int, err error) {
	params := map[string]string{"operation": "resize-logon", "size": fmt.Sprintf("%dx%d", width, height)}
	startParams(params, o)
	if err != nil {
		rc.Audit(plugin.AuditError, params, err)
		return
	}
	rc.Audit(plugin.AuditAllowed, params, nil)
}

// startParams names the program a logon runs, which a resize logon runs again.
func startParams(params map[string]string, o rdpOptions) {
	if o.program == "" {
		return
	}
	params["start_program"] = o.program
	if o.folder != "" {
		params["start_folder"] = o.folder
	}
}

// auditLogon records the program a logon starts in place of the desktop shell:
// it changes what runs on the target, and the connection's own update event
// does not say which fields changed.
func auditLogon(rc *plugin.RequestContext, o rdpOptions, err error) {
	if o.program == "" {
		return
	}
	params := map[string]string{"operation": "logon"}
	startParams(params, o)
	if err != nil {
		rc.Audit(plugin.AuditError, params, err)
		return
	}
	rc.Audit(plugin.AuditAllowed, params, nil)
}

// desktopSink is the browser's input path: keys and pointer through the
// bridge, resize requests to the desktop.
type desktopSink struct {
	*bridge
	*desktop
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
