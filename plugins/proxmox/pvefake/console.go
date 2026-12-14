package pvefake

import (
	"context"
	"crypto/des" //nolint:gosec // VNC authentication is defined with DES.
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// The fake VM console: vncproxy hands out a one-shot ticket, and the
// vncwebsocket accepts it as the VNC password the way PVE does, then serves a
// small framebuffer that paints a test pattern.

const (
	consoleWidth  = 1024
	consoleHeight = 640
	authTicket    = "PVE:root@pam:FAKE::ticket"
)

// consoleProxy is one vncproxy grant: PVE starts a proxy on its own port per
// request, so a client must echo the port it was handed.
type consoleProxy struct {
	vmid, port string
}

// tickets are the vncproxy tickets not yet used.
type tickets struct {
	mu   sync.Mutex
	open map[string]consoleProxy
}

func (t *tickets) issue(vmid string) (ticket, port string) {
	b := make([]byte, 13)
	_, _ = rand.Read(b)
	ticket = fmt.Sprintf("PVEVNC:%X::%x", b[:4], b[4:12])
	port = itoa(5900 + int(b[12])%100)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open == nil {
		t.open = map[string]consoleProxy{}
	}
	t.open[ticket] = consoleProxy{vmid: vmid, port: port}
	return ticket, port
}

// take spends a ticket for its guest and port; a ticket opens one console only.
func (t *tickets) take(ticket, vmid, port string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.open[ticket] != (consoleProxy{vmid: vmid, port: port}) {
		return false
	}
	delete(t.open, ticket)
	return true
}

// authenticated reports whether a request carries API credentials: the
// ticket cookie that /access/ticket hands out, or an API token header.
func authenticated(r *http.Request) bool {
	if c, err := r.Cookie("PVEAuthCookie"); err == nil && c.Value == authTicket {
		return true
	}
	return strings.HasPrefix(r.Header.Get("Authorization"), "PVEAPIToken=")
}

func (s *Server) vncProxy(w http.ResponseWriter, r *http.Request) {
	g, ok := findGuest("qemu", r.PathValue("vmid"))
	if !ok || !g.running() {
		http.Error(w, `{"data":null,"message":"VM is not running"}`, http.StatusInternalServerError)
		return
	}
	ticket, port := s.consoles.issue(itoa(g.vmid))
	Write(w, map[string]any{
		"port": port, "ticket": ticket,
		"user": "root@pam", "cert": "", "upid": UPID,
	})
}

func (s *Server) vncWebsocket(w http.ResponseWriter, r *http.Request) {
	if !authenticated(r) {
		http.Error(w, `{"data":null,"message":"authentication failure"}`, http.StatusUnauthorized)
		return
	}
	ticket := r.URL.Query().Get("vncticket")
	if !s.consoles.take(ticket, r.PathValue("vmid"), r.URL.Query().Get("port")) {
		http.Error(w, `{"data":null,"message":"invalid vnc ticket"}`, http.StatusUnauthorized)
		return
	}
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"binary"}})
	if err != nil {
		return
	}
	c.SetReadLimit(-1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	conn := websocket.NetConn(ctx, c, websocket.MessageBinary)
	defer func() { _ = conn.Close() }()
	_ = serveConsole(ctx, conn, ticket)
}

// serveConsole authenticates the client with the ticket as its VNC password,
// then splices it to a framebuffer server. The framebuffer server speaks the
// no-auth handshake, which the gateway's own client completes on a pipe.
func serveConsole(ctx context.Context, client net.Conn, password string) error {
	if err := vncAuthHandshake(client, password); err != nil {
		return err
	}
	inner, outer := net.Pipe()
	defer func() { _ = inner.Close(); _ = outer.Close() }()
	fb := rfb.NewFramebufferServer(inner, consoleWidth, consoleHeight)
	fb.PushPixels(0, 0, consoleWidth, consoleHeight, consoleWidth, 4, testPattern())
	plugin.Go("pvefake console framebuffer", func() { _ = fb.Serve(noInput{}) })
	serverInit, err := rfb.DialVNC(ctx, outer, "")
	if err != nil {
		return err
	}
	if _, err := client.Write(serverInit); err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	plugin.Go("pvefake console client to framebuffer", func() {
		defer func() { done <- struct{}{} }()
		_, _ = io.Copy(outer, client)
	})
	plugin.Go("pvefake console framebuffer to client", func() {
		defer func() { done <- struct{}{} }()
		_, _ = io.Copy(client, outer)
	})
	<-done
	return nil
}

// vncAuthHandshake is the server half of RFB 3.8 with VNC authentication, up
// to and including the client's ClientInit.
func vncAuthHandshake(c io.ReadWriter, password string) error {
	if _, err := io.WriteString(c, "RFB 003.008\n"); err != nil {
		return err
	}
	version := make([]byte, 12)
	if _, err := io.ReadFull(c, version); err != nil {
		return err
	}
	if !strings.HasPrefix(string(version), "RFB 003.") {
		return errors.New("not an RFB client")
	}
	if _, err := c.Write([]byte{1, 2}); err != nil {
		return err
	}
	chosen := make([]byte, 1)
	if _, err := io.ReadFull(c, chosen); err != nil {
		return err
	}
	challenge := make([]byte, 16)
	_, _ = rand.Read(challenge)
	if _, err := c.Write(challenge); err != nil {
		return err
	}
	response := make([]byte, 16)
	if _, err := io.ReadFull(c, response); err != nil {
		return err
	}
	if chosen[0] != 2 || subtle.ConstantTimeCompare(response, vncResponse(password, challenge)) != 1 {
		reason := "Authentication failed"
		msg := make([]byte, 8, 8+len(reason))
		binary.BigEndian.PutUint32(msg[0:], 1)
		binary.BigEndian.PutUint32(msg[4:], uint32(len(reason)))
		_, _ = c.Write(append(msg, reason...))
		return errors.New("vnc authentication failed")
	}
	if _, err := c.Write([]byte{0, 0, 0, 0}); err != nil {
		return err
	}
	_, err := io.ReadFull(c, make([]byte, 1))
	return err
}

// vncResponse is the challenge encrypted with DES under the password's first
// eight bytes, each bit-reversed, as VNC authentication defines it. It is
// written apart from the rfb client's own on purpose: an independent oracle,
// so one shared bug cannot make both sides agree.
func vncResponse(password string, challenge []byte) []byte {
	key := make([]byte, 8)
	copy(key, password)
	for i, b := range key {
		var r byte
		for range 8 {
			r, b = r<<1|b&1, b>>1
		}
		key[i] = r
	}
	block, _ := des.NewCipher(key) //nolint:gosec // VNC authentication is defined with DES.
	out := make([]byte, 16)
	block.Encrypt(out[:8], challenge[:8])
	block.Encrypt(out[8:], challenge[8:])
	return out
}

// testPattern is a dark screen with a row of colour bars, in BGRX.
func testPattern() []byte {
	bars := [][3]byte{{0x3b, 0x82, 0xf6}, {0x22, 0xc5, 0x5e}, {0xea, 0xb3, 0x08}, {0xef, 0x44, 0x44}, {0xa8, 0x55, 0xf7}}
	px := make([]byte, consoleWidth*consoleHeight*4)
	for y := range consoleHeight {
		for x := range consoleWidth {
			rgb := [3]byte{0x1e, 0x1e, 0x2e}
			if y >= consoleHeight/3 && y < consoleHeight*2/3 && x >= consoleWidth/8 && x < consoleWidth*7/8 {
				rgb = bars[(x-consoleWidth/8)*len(bars)/(consoleWidth*3/4)]
			}
			i := (y*consoleWidth + x) * 4
			px[i], px[i+1], px[i+2] = rgb[2], rgb[1], rgb[0]
		}
	}
	return px
}

type noInput struct{}

func (noInput) KeyEvent(bool, uint32)        {}
func (noInput) PointerEvent(uint8, int, int) {}
