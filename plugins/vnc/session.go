package vnc

import (
	"context"
	"fmt"
	"io"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Session holds the per-connection VNC dial parameters. VNC keeps no persistent
// upstream socket; each desktop channel dials fresh and authenticates.
type Session struct {
	net      plugin.NetTransport
	addr     string
	password string
	viewOnly bool
}

func (s *Session) HealthCheck(ctx context.Context) error {
	conn, err := s.net.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return fmt.Errorf("%w: dial vnc target: %v", plugin.ErrUnavailable, err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := rfb.DialVNC(ctx, conn, s.password); err != nil {
		return fmt.Errorf("%w: %v", plugin.ErrUnavailable, err)
	}
	return nil
}

func (s *Session) OpenChannel(ctx context.Context, req plugin.ChannelRequest) (plugin.Channel, error) {
	if req.Kind != plugin.StreamDesktop {
		return nil, plugin.ErrNotSupported
	}
	conn, err := s.net.DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return nil, fmt.Errorf("%w: dial vnc target: %v", plugin.ErrUnavailable, err)
	}
	serverInit, err := rfb.DialVNC(ctx, conn, s.password)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w: %v", plugin.ErrUnavailable, err)
	}
	return &desktopChannel{conn: conn, serverInit: serverInit, viewOnly: s.viewOnly}, nil
}

func (s *Session) Close() error { return nil }

// desktopChannel carries the authenticated upstream RFB byte stream.
type desktopChannel struct {
	conn       io.ReadWriteCloser
	serverInit []byte
	viewOnly   bool
}

func (c *desktopChannel) Kind() plugin.StreamKind     { return plugin.StreamDesktop }
func (c *desktopChannel) Read(p []byte) (int, error)  { return c.conn.Read(p) }
func (c *desktopChannel) Write(p []byte) (int, error) { return c.conn.Write(p) }
func (c *desktopChannel) Close() error                { return c.conn.Close() }
func (c *desktopChannel) ServerInit() []byte          { return c.serverInit }
func (c *desktopChannel) ViewOnly() bool              { return c.viewOnly }

// desktopStream bridges the browser's noVNC client to the authenticated
// upstream RFB session.
func desktopStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamDesktop})
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	si, ok := ch.(interface{ ServerInit() []byte })
	if !ok {
		return fmt.Errorf("%w: desktop channel missing server init", plugin.ErrUnavailable)
	}
	vo, _ := ch.(interface{ ViewOnly() bool })
	return rfb.BridgeDesktop(client.Context(), client, ch, si.ServerInit(), vo != nil && vo.ViewOnly())
}
