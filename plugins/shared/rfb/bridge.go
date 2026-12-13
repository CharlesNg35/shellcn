package rfb

import (
	"context"
	"fmt"
	"io"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ErrClosedBeforePicture reports an upstream that authenticated and then hung
// up before sending anything, as a server still starting up does. It is
// unavailability, so viewers retry instead of treating it as a session the
// remote ended.
var ErrClosedBeforePicture = fmt.Errorf("%w: the remote desktop closed before sending a picture", plugin.ErrUnavailable)

// BridgeDesktop connects a browser RFB client to an already-authenticated
// upstream VNC session: it completes the gateway-side handshake (Security
// None), forwards the upstream ServerInit, then splices raw RFB bytes both
// ways until either side closes or ctx ends. A viewOnly bridge drops the
// browser's input before it reaches the upstream.
func BridgeDesktop(ctx context.Context, client, upstream io.ReadWriter, serverInit []byte, viewOnly bool) error {
	if err := ServerHandshakeNone(client); err != nil {
		return err
	}
	if _, err := client.Write(serverInit); err != nil {
		return err
	}
	errc := make(chan error, 2)
	go func() {
		n, err := io.Copy(client, upstream)
		if n == 0 && ignoreEOF(err) == nil {
			err = ErrClosedBeforePicture
		}
		errc <- err
	}()
	go func() {
		if viewOnly {
			errc <- FilterViewOnly(upstream, client)
			return
		}
		_, err := io.Copy(upstream, client)
		errc <- err
	}()
	select {
	case <-ctx.Done():
		return nil
	case err := <-errc:
		return ignoreEOF(err)
	}
}
