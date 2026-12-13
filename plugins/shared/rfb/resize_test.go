package rfb

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
)

type resizeSink struct {
	recordingSink
	mu       sync.Mutex
	requests [][2]int
}

func (r *resizeSink) RequestResize(w, h int) {
	r.mu.Lock()
	r.requests = append(r.requests, [2]int{w, h})
	r.mu.Unlock()
}

func (r *resizeSink) seen() [][2]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][2]int(nil), r.requests...)
}

type updateRect struct {
	Rect
	enc  int32
	body []byte
}

// readUpdate parses one FramebufferUpdate holding Raw, ExtendedDesktopSize and
// Cursor rectangles.
func readUpdate(t *testing.T, c net.Conn) []updateRect {
	t.Helper()
	head := make([]byte, 4)
	if _, err := io.ReadFull(c, head); err != nil {
		t.Fatalf("read update header: %v", err)
	}
	n := int(binary.BigEndian.Uint16(head[2:]))
	out := make([]updateRect, 0, n)
	for range n {
		h := make([]byte, 12)
		if _, err := io.ReadFull(c, h); err != nil {
			t.Fatalf("read rect header: %v", err)
		}
		r := updateRect{
			Rect: Rect{
				X: int(binary.BigEndian.Uint16(h[0:])), Y: int(binary.BigEndian.Uint16(h[2:])),
				W: int(binary.BigEndian.Uint16(h[4:])), H: int(binary.BigEndian.Uint16(h[6:])),
			},
			enc: int32(binary.BigEndian.Uint32(h[8:])),
		}
		size := 0
		switch r.enc {
		case encRaw:
			size = r.W * r.H * 4
		case encExtendedDesktopSize:
			size = 4 + 16
		case encCursor:
			size = r.W*r.H*4 + (r.W+7)/8*r.H
		default:
			t.Fatalf("unexpected encoding %d", r.enc)
		}
		r.body = make([]byte, size)
		if _, err := io.ReadFull(c, r.body); err != nil {
			t.Fatalf("read rect body: %v", err)
		}
		out = append(out, r)
	}
	return out
}

func requestUpdate(t *testing.T, c net.Conn, incremental bool) {
	t.Helper()
	inc := byte(0)
	if incremental {
		inc = 1
	}
	if _, err := c.Write([]byte{msgFramebufferUpdateRequest, inc, 0, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}); err != nil {
		t.Fatal(err)
	}
}

func setDesktopSize(w, h int) []byte {
	b := []byte{msgSetDesktopSize, 0}
	b = binary.BigEndian.AppendUint16(b, uint16(w))
	b = binary.BigEndian.AppendUint16(b, uint16(h))
	b = append(b, 1, 0)
	var screen [16]byte
	binary.BigEndian.PutUint16(screen[8:], uint16(w))
	binary.BigEndian.PutUint16(screen[10:], uint16(h))
	return append(b, screen[:]...)
}

func startResizable(t *testing.T, sink InputSink) (*FramebufferServer, net.Conn) {
	t.Helper()
	srv, cli := pipe(t)
	s := NewFramebufferServer(srv, 4, 4)
	go func() { _ = s.Serve(sink) }()
	clientHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatalf("read server init: %v", err)
	}
	if _, err := cli.Write(setEncodings(encRaw, encExtendedDesktopSize)); err != nil {
		t.Fatal(err)
	}
	return s, cli
}

func TestFirstUpdateAnnouncesResizableDesktop(t *testing.T) {
	_, cli := startResizable(t, &resizeSink{})
	requestUpdate(t, cli, false)
	rects := readUpdate(t, cli)
	if len(rects) != 2 || rects[0].enc != encExtendedDesktopSize {
		t.Fatalf("first update = %+v, want the desktop size announcement then pixels", rects)
	}
	if got := rects[0].Rect; got != (Rect{X: resizeReasonServer, Y: resizeStatusOK, W: 4, H: 4}) {
		t.Fatalf("announcement = %+v", got)
	}
}

func TestSetDesktopSizeResizesThroughTheSink(t *testing.T) {
	sink := &resizeSink{}
	s, cli := startResizable(t, sink)
	requestUpdate(t, cli, false)
	readUpdate(t, cli)

	if _, err := cli.Write(setDesktopSize(640, 480)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool { return len(sink.seen()) == 1 })
	if got := sink.seen()[0]; got != [2]int{640, 480} {
		t.Fatalf("resize request = %v", got)
	}
	s.PushBitmap(0, 0, 4, 4, 4, make([]byte, 64))
	s.Resize(640, 480, true)
	requestUpdate(t, cli, true)
	rects := readUpdate(t, cli)
	if rects[0].enc != encExtendedDesktopSize || rects[0].Rect != (Rect{X: resizeReasonClient, Y: resizeStatusOK, W: 640, H: 480}) {
		t.Fatalf("resize reply = %+v", rects[0])
	}
	if len(rects) != 2 || rects[1].Rect != (Rect{W: 640, H: 480}) {
		t.Fatalf("after resize the whole new desktop must follow, got %+v", rects[1:])
	}
	if w, h := s.Size(); w != 640 || h != 480 {
		t.Fatalf("size = %dx%d", w, h)
	}
}

func TestSetDesktopSizeIsRefusedWithoutAResizer(t *testing.T) {
	cases := map[string]struct {
		sink   InputSink
		w, h   int
		status int
	}{
		"no resizer":   {&recordingSink{}, 640, 480, resizeStatusProhibited},
		"too small":    {&resizeSink{}, 10, 10, resizeStatusInvalid},
		"too large":    {&resizeSink{}, 9000, 480, resizeStatusInvalid},
		"rejected now": {&resizeSink{}, 640, 480, resizeStatusInvalid},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s, cli := startResizable(t, tc.sink)
			requestUpdate(t, cli, false)
			readUpdate(t, cli)
			if _, err := cli.Write(setDesktopSize(tc.w, tc.h)); err != nil {
				t.Fatal(err)
			}
			if name == "rejected now" {
				sink := tc.sink.(*resizeSink)
				waitFor(t, func() bool { return len(sink.seen()) == 1 })
				s.RejectResize()
			}
			requestUpdate(t, cli, true)
			rects := readUpdate(t, cli)
			want := Rect{X: resizeReasonClient, Y: tc.status, W: 4, H: 4}
			if len(rects) != 1 || rects[0].enc != encExtendedDesktopSize || rects[0].Rect != want {
				t.Fatalf("reply = %+v, want %+v", rects, want)
			}
		})
	}
}

func TestPushAfterShrinkIsClipped(t *testing.T) {
	s := NewFramebufferServer(nil, 800, 600)
	s.Resize(300, 200, false)
	s.PushBitmap(250, 150, 100, 100, 4, make([]byte, 100*100*4))
	if len(s.dirty) != 1 || s.dirty[0] != (Rect{X: 250, Y: 150, W: 50, H: 50}) {
		t.Fatalf("dirty = %+v", s.dirty)
	}
}
