package rdp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/x90skysn3k/grdp/core"
	"github.com/x90skysn3k/grdp/glog"
	"github.com/x90skysn3k/grdp/protocol/nla"
	"github.com/x90skysn3k/grdp/protocol/pdu"
	"github.com/x90skysn3k/grdp/protocol/sec"
	"github.com/x90skysn3k/grdp/protocol/t125"
	"github.com/x90skysn3k/grdp/protocol/t125/gcc"
	"github.com/x90skysn3k/grdp/protocol/tpkt"
	"github.com/x90skysn3k/grdp/protocol/x224"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const defaultLoginTimeout = 20 * time.Second

var initGlog sync.Once

// silenceGlog configures grdp's package-global logger once; grdp's own client
// reassigns it on every connection, which races between concurrent sessions.
func silenceGlog() {
	initGlog.Do(func() {
		glog.SetLogger(log.New(io.Discard, "", 0))
		glog.SetLevel(glog.NONE)
	})
}

type dialer func(ctx context.Context, network, addr string) (net.Conn, error)

var defaultDial dialer = (&net.Dialer{}).DialContext

type rdpOptions struct {
	addr     string
	domain   string
	user     string
	password string
	width    int
	height   int
	tls      tlsPolicy
	dial     dialer
	timeout  time.Duration
	viewOnly bool
	// unicodeText types toolbar text as Unicode instead of US scancodes.
	unicodeText bool
	// keyboard is the remote layout id, perf the performance flags, and
	// program/folder the start program, all sent at logon.
	keyboard uint32
	perf     uint32
	program  string
	folder   string
}

// rdpHandlers receive grdp's asynchronous session events. They are registered
// before the connection starts so no early update or error is lost.
type rdpHandlers struct {
	bitmap func([]pdu.BitmapData)
	cursor func(*rfb.Cursor)
	closed func(error)
	// clipboard receives text copied on the remote desktop.
	clipboard func(string)
}

// rdpClient is a session built from grdp's protocol layers. Owning the stack
// (rather than grdp's Client) gives access to the PDU layer for full keyboard
// and wheel input, lets ShellCN verify the server certificate, and reports
// login success only once the server activates the session.
type rdpClient struct {
	sock  *core.SocketLayer
	tpkt  *tpkt.TPKT
	pdu   *pdu.Client
	guard *certGuard
	clip  *cliprdr

	inputMu   sync.Mutex
	closeOnce sync.Once
}

// dialRDP connects and waits until the server activates the session, the
// login fails, or the timeout elapses. ctx must outlive the session: grdp's
// read loop stops when it is cancelled.
func dialRDP(ctx context.Context, o rdpOptions, h rdpHandlers) (*rdpClient, error) {
	silenceGlog()
	if o.dial == nil {
		o.dial = defaultDial
	}
	if o.timeout <= 0 {
		o.timeout = defaultLoginTimeout
	}
	dialCtx, cancelDial := context.WithTimeout(ctx, o.timeout)
	conn, err := o.dial(dialCtx, "tcp", o.addr)
	cancelDial()
	if err != nil {
		return nil, fmt.Errorf("%w: dial rdp host: %w", plugin.ErrUnavailable, err)
	}
	host, _, _ := net.SplitHostPort(o.addr)
	gate := newReadGate(conn)
	c := &rdpClient{guard: newCertGuard(gate, o.tls.verifier(host))}
	_ = conn.SetDeadline(time.Now().Add(o.timeout))

	c.sock = core.NewSocketLayer(c.guard)
	c.tpkt = tpkt.New(c.sock, nla.NewNTLMv2(o.domain, o.user, o.password))
	x := x224.New(c.tpkt)
	mcs := t125.NewMCSClient(x)
	secLayer := sec.NewClient(mcs)
	c.pdu = pdu.NewClient(secLayer)

	mcs.SetClientDesktop(uint16(o.width), uint16(o.height))
	applyLogonSettings(mcs, secLayer, o)
	c.clip = openClipboard(mcs, secLayer, &c.inputMu, h.clipboard)
	secLayer.SetUser(o.user)
	secLayer.SetPwd(o.password)
	secLayer.SetDomain(o.domain)
	c.tpkt.SetFastPathListener(secLayer)
	if h.cursor != nil {
		secLayer.SetFastPathListener(newPointerTap(c.pdu, h.cursor))
	} else {
		secLayer.SetFastPathListener(c.pdu)
	}

	result := make(chan error, 1)
	report := func(err error) {
		select {
		case result <- err:
		default:
		}
	}
	var ready sync.Once
	var isReady bool
	var readyMu sync.Mutex
	c.pdu.On("ready", func() {
		ready.Do(func() {
			readyMu.Lock()
			isReady = true
			readyMu.Unlock()
			report(nil)
		})
	})
	c.pdu.On("error", func(e error) {
		readyMu.Lock()
		established := isReady
		readyMu.Unlock()
		if !established {
			report(c.classify(e))
			return
		}
		if h.closed != nil {
			h.closed(e)
		}
	})
	c.pdu.On("close", func() {
		readyMu.Lock()
		established := isReady
		readyMu.Unlock()
		if !established {
			report(fmt.Errorf("%w: rdp server closed the connection during login", plugin.ErrUnauthorized))
			return
		}
		if h.closed != nil {
			h.closed(io.EOF)
		}
	})
	if h.bitmap != nil {
		c.pdu.On("bitmap", h.bitmap)
	}
	if o.tls.mode != tlsModeInsecure {
		// Standard RDP security cannot be verified, so it is only allowed when
		// certificate verification is explicitly off.
		x.SetRequestedProtocol(x224.PROTOCOL_SSL | x224.PROTOCOL_HYBRID)
		x.On("connect", func(proto uint32) {
			if proto == x224.PROTOCOL_RDP {
				report(fmt.Errorf("%w: rdp server does not support TLS; set certificate verification to \"Do not verify\" to connect with legacy RDP security", plugin.ErrUnavailable))
				c.abort()
			}
		})
	}

	err = x.Connect(ctx)
	gate.open()
	if err != nil {
		c.abort()
		return nil, c.classify(err)
	}
	timer := time.NewTimer(o.timeout)
	defer timer.Stop()
	select {
	case err := <-result:
		if err != nil {
			c.abort()
			return nil, err
		}
	case <-timer.C:
		c.abort()
		return nil, fmt.Errorf("%w: rdp login timed out after %s", plugin.ErrUnavailable, o.timeout)
	case <-ctx.Done():
		c.abort()
		return nil, ctx.Err()
	}
	_ = c.sock.SetDeadline(time.Time{})
	return c, nil
}

// classify maps a grdp failure to the plugin error taxonomy, preferring the
// certificate verdict when the guard rejected the server.
func (c *rdpClient) classify(err error) error {
	if gerr := c.guard.Err(); gerr != nil {
		return gerr
	}
	var rerr *core.RDPError
	if errors.As(err, &rerr) {
		switch rerr.Kind {
		case core.ErrKindAuth:
			return fmt.Errorf("%w: the RDP server rejected the username or password", plugin.ErrUnauthorized)
		case core.ErrKindTimeout:
			return fmt.Errorf("%w: rdp login timed out: %w", plugin.ErrUnavailable, err)
		}
		if closedDuringSignIn(rerr) {
			return fmt.Errorf("%w: the server closed the connection during sign-in; the credentials may be wrong", plugin.ErrUnauthorized)
		}
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return fmt.Errorf("%w: rdp login timed out: %w", plugin.ErrUnavailable, err)
	}
	return fmt.Errorf("%w: rdp connection failed: %w", plugin.ErrUnavailable, err)
}

// nlaReplyToCredentials is grdp's name for the CredSSP step that waits for the
// server's answer to the NTLM authenticate message; grdp exposes no other marker
// of how far NLA got. TestDialRDPServerClosingAfterCredentialsReportsSignIn drives
// grdp's real exchange, so a rename upstream fails that test instead of
// silently passing.
const nlaReplyToCredentials = "read NLA pubkey response"

// closedDuringSignIn reports a server that ends the session with an orderly
// close right after receiving the credentials instead of answering them, which
// xrdp does for a wrong password rather than sending a CredSSP error code. Only
// a clean EOF counts: a reset, timeout or truncated frame is a network failure.
func closedDuringSignIn(err *core.RDPError) bool {
	return err.Kind == core.ErrKindNetwork &&
		err.Message == nlaReplyToCredentials &&
		errors.Is(err.Wrapped, io.EOF)
}

// applyLogonSettings puts the keyboard layout, performance flags and start
// program into the connect data and logon info grdp sends.
func applyLogonSettings(mcs *t125.MCSClient, secLayer *sec.Client, o rdpOptions) {
	if core := mcsCoreData(mcs); core != nil && o.keyboard != 0 {
		core.KbdLayout = gcc.KeyboardLayout(o.keyboard)
	}
	info := secInfo(secLayer)
	if info == nil {
		return
	}
	if info.ExtendedInfo != nil {
		info.ExtendedInfo.PerformanceFlags = o.perf
	}
	if o.program != "" {
		info.AlternateShell = utf16z(o.program)
		if o.folder != "" {
			info.WorkingDir = utf16z(o.folder)
		}
	}
}

// utf16z encodes s as NUL-terminated UTF-16LE, as logon info strings are.
func utf16z(s string) []byte {
	units := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(units)+2)
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return append(out, 0, 0)
}

// openClipboard registers the cliprdr channel for the logon, or returns nil
// when grdp's connect data is out of reach. Channel writes share the input
// lock: replies leave from grdp's read loop while input leaves from the browser's.
func openClipboard(mcs *t125.MCSClient, secLayer *sec.Client, writeMu *sync.Mutex, onRemote func(string)) *cliprdr {
	channels := mcsNetworkData(mcs)
	if channels == nil {
		return nil
	}
	channels.AddVirtualChannel(cliprdrChannel, uint32(gcc.CHANNEL_OPTION_INITIALIZED|gcc.CHANNEL_OPTION_ENCRYPT_RDP|gcc.CHANNEL_OPTION_COMPRESS_RDP))
	secLayer.SetChannelSender(mcs)
	clip := newCliprdr(func(b []byte) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_, _ = secLayer.SendToChannel(cliprdrChannel, b)
	}, onRemote)
	secLayer.On("channel", func(name string, data []byte) {
		if name == cliprdrChannel {
			clip.receive(data)
		}
	})
	return clip
}

// setClipboard offers text to the remote clipboard.
func (c *rdpClient) setClipboard(text string) {
	if c.clip != nil {
		c.clip.setLocal(text)
	}
}

func (c *rdpClient) send(kind uint16, events ...pdu.InputEventsInterface) {
	c.inputMu.Lock()
	defer c.inputMu.Unlock()
	c.pdu.SendInputEvents(kind, events)
}

// abort ends a login that has not completed. grdp's read loop may still be in
// StartTLS, which assigns the socket's TLS conn without a lock, so closing the
// raw connection is the only safe way to stop it; the handshake then fails.
func (c *rdpClient) abort() {
	c.closeOnce.Do(func() { _ = c.guard.Close() })
}

func (c *rdpClient) Close() {
	c.closeOnce.Do(func() {
		if c.tpkt != nil {
			_ = c.tpkt.Close()
		} else if c.guard != nil {
			_ = c.guard.Close()
		}
	})
}
