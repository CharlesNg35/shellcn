package rfb

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func pipe(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = srv.Close(); _ = cli.Close() })
	return srv, cli
}

func TestDialVNCRejectsOversizedServerName(t *testing.T) {
	srv, cli := pipe(t)
	go func() {
		_, _ = srv.Write([]byte(protocolVersion))
		_, _ = io.ReadFull(srv, make([]byte, 12))
		_, _ = srv.Write([]byte{1, secNone})
		_, _ = io.ReadFull(srv, make([]byte, 1))
		_, _ = srv.Write([]byte{0, 0, 0, 0})
		_, _ = io.ReadFull(srv, make([]byte, 1))
		head := buildServerInit(800, 600, "")
		binary.BigEndian.PutUint32(head[20:], 0xffffffff)
		_, _ = srv.Write(head)
	}()
	_, err := DialVNC(context.Background(), cli, "")
	if err == nil || !strings.Contains(err.Error(), "server name") {
		t.Fatalf("DialVNC error = %v, want server name length rejection", err)
	}
}

func TestDialVNCCapsFailureReason(t *testing.T) {
	srv, cli := pipe(t)
	go func() {
		_, _ = srv.Write([]byte(protocolVersion))
		_, _ = io.ReadFull(srv, make([]byte, 12))
		_, _ = srv.Write([]byte{0}) // no security types: a reason follows
		writeInt32(srv, -1)         // claims a 4 GiB reason
		_, _ = srv.Write(bytes.Repeat([]byte("x"), maxReasonLength+10))
	}()
	_, err := DialVNC(context.Background(), cli, "")
	if err == nil {
		t.Fatal("DialVNC succeeded, want rejection")
	}
	if got := len(err.Error()); got > maxReasonLength+100 {
		t.Fatalf("error carries %d bytes of reason, want at most %d", got, maxReasonLength)
	}
}

func failedLogin(t *testing.T, version string, reason []byte) error {
	t.Helper()
	srv, cli := pipe(t)
	go func() {
		_, _ = srv.Write([]byte(version))
		_, _ = io.ReadFull(srv, make([]byte, 12))
		_, _ = srv.Write([]byte{1, secVNCAuth})
		_, _ = io.ReadFull(srv, make([]byte, 1))
		_, _ = srv.Write(make([]byte, 16))
		_, _ = io.ReadFull(srv, make([]byte, 16))
		writeInt32(srv, 1)
		if reason != nil {
			writeInt32(srv, int32(len(reason)))
			_, _ = srv.Write(reason)
		}
	}()
	_, err := DialVNC(context.Background(), cli, "secret")
	if !errors.Is(err, plugin.ErrUnauthorized) {
		t.Fatalf("DialVNC error = %v, want ErrUnauthorized", err)
	}
	return err
}

func TestDialVNCShowsTheServersLoginFailureReason(t *testing.T) {
	err := failedLogin(t, protocolVersion, []byte("Too many authentication failures\r\n\x1b[31m"))
	if msg := plugin.UserMessage(err); msg != "the VNC server refused the login: Too many authentication failures [31m" {
		t.Fatalf("message = %q, want the server's reason on one line", msg)
	}
}

func TestDialVNCWithoutAReasonSaysThePasswordWasRejected(t *testing.T) {
	for name, tc := range map[string]struct {
		version string
		reason  []byte
	}{
		"3.8 empty reason": {protocolVersion, []byte{}},
		"3.7 no reason":    {"RFB 003.007\n", nil},
	} {
		t.Run(name, func(t *testing.T) {
			err := failedLogin(t, tc.version, tc.reason)
			if msg := plugin.UserMessage(err); msg != "the VNC server rejected the password" {
				t.Fatalf("message = %q", msg)
			}
		})
	}
}

func TestDialVNCTimesOutOnSilentServer(t *testing.T) {
	_, cli := pipe(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := DialVNC(ctx, cli, "")
	if err == nil {
		t.Fatal("DialVNC succeeded against a silent server")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("DialVNC took %s, want it bounded by the deadline", elapsed)
	}
}

func TestDialVNCRejectsNonRFBServer(t *testing.T) {
	srv, cli := pipe(t)
	go func() { _, _ = srv.Write([]byte("HTTP/1.1 400")) }()
	if _, err := DialVNC(context.Background(), cli, ""); !errors.Is(err, errVersion) {
		t.Fatalf("DialVNC error = %v, want errVersion", err)
	}
}

func TestDialVNCSpeaksRFB33(t *testing.T) {
	srv, cli := pipe(t)
	want := buildServerInit(640, 480, "old")
	go func() {
		_, _ = srv.Write([]byte("RFB 003.003\n"))
		ver := make([]byte, 12)
		_, _ = io.ReadFull(srv, ver)
		if string(ver) != "RFB 003.003\n" {
			return
		}
		writeInt32(srv, secVNCAuth) // server dictates VNC auth
		_, _ = srv.Write(make([]byte, 16))
		_, _ = io.ReadFull(srv, make([]byte, 16))
		writeInt32(srv, 0)
		_, _ = io.ReadFull(srv, make([]byte, 1))
		_, _ = srv.Write(want)
	}()
	got, err := DialVNC(context.Background(), cli, "secret")
	if err != nil {
		t.Fatalf("DialVNC: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("server init = %v, want %v", got, want)
	}
}

func TestDialVNC37NoneSkipsSecurityResult(t *testing.T) {
	srv, cli := pipe(t)
	want := buildServerInit(640, 480, "tiger")
	go func() {
		_, _ = srv.Write([]byte("RFB 003.007\n"))
		_, _ = io.ReadFull(srv, make([]byte, 12))
		_, _ = srv.Write([]byte{1, secNone})
		_, _ = io.ReadFull(srv, make([]byte, 1))
		_, _ = io.ReadFull(srv, make([]byte, 1)) // ClientInit, no SecurityResult in 3.7
		_, _ = srv.Write(want)
	}()
	got, err := DialVNC(context.Background(), cli, "")
	if err != nil {
		t.Fatalf("DialVNC: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("server init = %v, want %v", got, want)
	}
}

func TestBridgeDesktopSplicesAfterHandshake(t *testing.T) {
	browserSide, browser := pipe(t)
	upstreamSide, upstream := pipe(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	si := buildServerInit(10, 10, "vm")
	done := make(chan error, 1)
	go func() { done <- BridgeDesktop(ctx, browserSide, upstreamSide, si, false) }()

	clientHandshake(t, browser)
	got := make([]byte, len(si))
	if _, err := io.ReadFull(browser, got); err != nil || !bytes.Equal(got, si) {
		t.Fatalf("server init = %v (%v)", got, err)
	}
	go func() { _, _ = browser.Write([]byte("key")) }()
	buf := make([]byte, 3)
	if _, err := io.ReadFull(upstream, buf); err != nil || string(buf) != "key" {
		t.Fatalf("upstream got %q (%v)", buf, err)
	}
	go func() { _, _ = upstream.Write([]byte("frame")) }()
	buf = make([]byte, 5)
	if _, err := io.ReadFull(browser, buf); err != nil || string(buf) != "frame" {
		t.Fatalf("browser got %q (%v)", buf, err)
	}
	_ = upstream.Close()
	if err := <-done; err != nil {
		t.Fatalf("BridgeDesktop: %v", err)
	}
}

func clientHandshake(t *testing.T, c net.Conn) {
	t.Helper()
	steps := []func() error{
		func() error { _, err := io.ReadFull(c, make([]byte, 12)); return err },
		func() error { _, err := c.Write([]byte(protocolVersion)); return err },
		func() error { _, err := io.ReadFull(c, make([]byte, 2)); return err },
		func() error { _, err := c.Write([]byte{secNone}); return err },
		func() error { _, err := io.ReadFull(c, make([]byte, 4)); return err },
		func() error { _, err := c.Write([]byte{1}); return err },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			t.Fatalf("client handshake: %v", err)
		}
	}
}

func TestDirtyRectsStayBoundedForSlowClient(t *testing.T) {
	s := NewFramebufferServer(nil, 1920, 1080)
	px := make([]byte, 8*8*4)
	for i := range 20000 {
		s.PushBitmap((i*37)%1900, (i*11)%1070, 8, 8, 4, px)
	}
	if n := len(s.dirty); n > maxDirtyRects {
		t.Fatalf("dirty list grew to %d rects, want at most %d", n, maxDirtyRects)
	}
	box := boundingBox(s.dirty)
	if box.X > 0 || box.Y > 0 || box.X+box.W < 1900 || box.Y+box.H < 1070 {
		t.Fatalf("collapsed damage %+v lost pushed regions", box)
	}
}

func TestPushPixelsHonoursStride(t *testing.T) {
	s := NewFramebufferServer(nil, 2, 1)
	// A 3-pixel-wide padded source row of which 2 pixels are visible.
	data := []byte{1, 2, 3, 0, 4, 5, 6, 0, 9, 9, 9, 0}
	s.PushPixels(0, 0, 2, 1, 3, 4, data)
	if want := []byte{3, 2, 1, 0, 6, 5, 4, 0}; !bytes.Equal(s.fb, want) {
		t.Fatalf("fb = %v, want %v", s.fb, want)
	}
}

func TestPixelConvertersMatchReference(t *testing.T) {
	src := []byte{10, 20, 30, 40, 50, 60, 70, 80, 90, 100, 110, 120}
	cases := map[int][]byte{
		4: {30, 20, 10, 0, 70, 60, 50, 0, 110, 100, 90, 0},
		3: {30, 20, 10, 0, 60, 50, 40, 0, 90, 80, 70, 0, 120, 110, 100, 0},
	}
	for bpp, want := range cases {
		dst := make([]byte, len(src)/bpp*4)
		pixelConverter(bpp)(dst, src)
		if !bytes.Equal(dst, want) {
			t.Errorf("bpp %d: got %v, want %v", bpp, dst, want)
		}
	}
	dst := make([]byte, 4)
	pixelConverter(2)(dst, []byte{0x1f, 0xf8}) // RGB565 magenta, little-endian
	if want := []byte{0xf8, 0, 0xf8, 0}; !bytes.Equal(dst, want) {
		t.Errorf("rgb565: got %v, want %v", dst, want)
	}
}

type recordingSink struct {
	mu        sync.Mutex
	keys      []uint32
	scancodes [][2]uint32
	clip      []string
}

func (r *recordingSink) KeyEvent(_ bool, keysym uint32) {
	r.mu.Lock()
	r.keys = append(r.keys, keysym)
	r.mu.Unlock()
}
func (r *recordingSink) PointerEvent(uint8, int, int) {}
func (r *recordingSink) ScancodeEvent(_ bool, keysym, keycode uint32) {
	r.mu.Lock()
	r.scancodes = append(r.scancodes, [2]uint32{keysym, keycode})
	r.mu.Unlock()
}

func (r *recordingSink) ClientCutText(text string) {
	r.mu.Lock()
	r.clip = append(r.clip, text)
	r.mu.Unlock()
}

func (r *recordingSink) snapshot() ([]uint32, [][2]uint32, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]uint32(nil), r.keys...), append([][2]uint32(nil), r.scancodes...), append([]string(nil), r.clip...)
}

func serveFramebuffer(t *testing.T, sink InputSink) (net.Conn, chan error) {
	t.Helper()
	srv, cli := pipe(t)
	s := NewFramebufferServer(srv, 4, 4)
	done := make(chan error, 1)
	go func() { done <- s.Serve(sink) }()
	clientHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatalf("read server init: %v", err)
	}
	return cli, done
}

func setEncodings(encs ...int32) []byte {
	b := []byte{msgSetEncodings, 0, 0, byte(len(encs))}
	for _, e := range encs {
		b = binary.BigEndian.AppendUint32(b, uint32(e))
	}
	return b
}

func TestQEMUExtendedKeyEventsReachScancodeSink(t *testing.T) {
	sink := &recordingSink{}
	cli, _ := serveFramebuffer(t, sink)
	go func() {
		_, _ = cli.Write(setEncodings(encRaw, pseudoEncodingQEMUKeyEvent))
		_, _ = cli.Write([]byte{msgFramebufferUpdateRequest, 0, 0, 0, 0, 0, 0, 4, 0, 4})
	}()
	announce := make([]byte, 16)
	if _, err := io.ReadFull(cli, announce); err != nil {
		t.Fatalf("read announcement: %v", err)
	}
	if enc := int32(binary.BigEndian.Uint32(announce[12:])); enc != pseudoEncodingQEMUKeyEvent {
		t.Fatalf("first update encoding = %d, want the QEMU key pseudo-encoding", enc)
	}
	go func() { _, _ = io.Copy(io.Discard, cli) }()

	msg := []byte{msgQEMU, qemuExtendedKeyEvent, 0, 1}
	msg = binary.BigEndian.AppendUint32(msg, 0xff52)
	msg = binary.BigEndian.AppendUint32(msg, 0xc8) // ArrowUp: 0xE0 0x48
	if _, err := cli.Write(msg); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, sc, _ := sink.snapshot(); return len(sc) == 1 })
	if _, sc, _ := sink.snapshot(); sc[0] != [2]uint32{0xff52, 0xc8} {
		t.Fatalf("scancode event = %v", sc[0])
	}
}

func TestClientCutTextIsCappedAndDelivered(t *testing.T) {
	sink := &recordingSink{}
	cli, _ := serveFramebuffer(t, sink)
	go func() { _, _ = io.Copy(io.Discard, cli) }()

	oversized := []byte{msgClientCutText, 0, 0, 0}
	oversized = binary.BigEndian.AppendUint32(oversized, maxCutText+1)
	oversized = append(oversized, bytes.Repeat([]byte{'a'}, maxCutText+1)...)
	small := []byte{msgClientCutText, 0, 0, 0}
	small = binary.BigEndian.AppendUint32(small, 3)
	small = append(small, 'h', 0xe9, '!')
	if _, err := cli.Write(append(oversized, small...)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { _, _, clip := sink.snapshot(); return len(clip) == 1 })
	if _, _, clip := sink.snapshot(); clip[0] != "hé!" {
		t.Fatalf("clipboard = %q, want latin-1 decoded text", clip[0])
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestBridgeDesktopReportsAnUpstreamThatHangsUpBeforeAPicture(t *testing.T) {
	browserSide, browser := pipe(t)
	upstreamSide, upstream := pipe(t)
	si := buildServerInit(10, 10, "vm")
	done := make(chan error, 1)
	go func() { done <- BridgeDesktop(context.Background(), browserSide, upstreamSide, si, false) }()

	clientHandshake(t, browser)
	if _, err := io.ReadFull(browser, make([]byte, len(si))); err != nil {
		t.Fatal(err)
	}
	_ = upstream.Close()
	select {
	case err := <-done:
		if !errors.Is(err, ErrClosedBeforePicture) || !errors.Is(err, plugin.ErrUnavailable) {
			t.Fatalf("err = %v, want a retryable closed-before-picture error", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not end")
	}
}

type panickingUpstream struct{ io.Writer }

func (panickingUpstream) Read([]byte) (int, error) { panic("upstream decoder broke") }

func TestBridgeDesktopEndsWithAnErrorWhenTheUpstreamPanics(t *testing.T) {
	browserSide, browser := pipe(t)
	si := buildServerInit(10, 10, "vm")
	done := make(chan error, 1)
	go func() {
		done <- BridgeDesktop(context.Background(), browserSide, panickingUpstream{io.Discard}, si, false)
	}()
	clientHandshake(t, browser)
	if _, err := io.ReadFull(browser, make([]byte, len(si))); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, plugin.ErrPanicked) {
			t.Fatalf("err = %v, want ErrPanicked", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("bridge did not end")
	}
}
