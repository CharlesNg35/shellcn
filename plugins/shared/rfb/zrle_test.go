package rfb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"testing"
)

// zrleDecoder is a strict RFC 6143 ZRLE decoder for the native pixel format.
// It keeps one inflater for the whole stream and rejects anything a lenient
// client would silently mis-render.
type zrleDecoder struct {
	compressed bytes.Buffer
	zr         io.Reader
	subs       map[byte]int
}

type zrleRect struct {
	Rect
	data []byte
}

func newZRLEDecoder() *zrleDecoder {
	return &zrleDecoder{subs: map[byte]int{}}
}

// decodeUpdate parses a FramebufferUpdate made only of ZRLE rectangles and
// paints them into fb (width w, native RGBX).
func (d *zrleDecoder) decodeUpdate(msg []byte, fb []byte, w int) error {
	if len(msg) < 4 || msg[0] != 0 {
		return errors.New("not a FramebufferUpdate")
	}
	n := int(binary.BigEndian.Uint16(msg[2:]))
	r := bytes.NewReader(msg[4:])
	for range n {
		var hdr [16]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return err
		}
		rc := Rect{
			X: int(binary.BigEndian.Uint16(hdr[0:])), Y: int(binary.BigEndian.Uint16(hdr[2:])),
			W: int(binary.BigEndian.Uint16(hdr[4:])), H: int(binary.BigEndian.Uint16(hdr[6:])),
		}
		if enc := int32(binary.BigEndian.Uint32(hdr[8:])); enc != encZRLE {
			return fmt.Errorf("encoding %d, want ZRLE", enc)
		}
		data := make([]byte, binary.BigEndian.Uint32(hdr[12:]))
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		if err := d.decodeRect(zrleRect{rc, data}, fb, w); err != nil {
			return err
		}
	}
	if r.Len() != 0 {
		return fmt.Errorf("%d trailing bytes", r.Len())
	}
	return nil
}

// decodeRect inflates exactly the bytes this rectangle carries: a rectangle
// whose tiles need data from a later rectangle fails, as it does in noVNC.
func (d *zrleDecoder) decodeRect(rc zrleRect, fb []byte, w int) error {
	d.compressed.Write(rc.data)
	if d.zr == nil {
		zr, err := zlib.NewReader(&d.compressed)
		if err != nil {
			return err
		}
		d.zr = zr
	}
	for ty := 0; ty < rc.H; ty += zrleTile {
		th := min(zrleTile, rc.H-ty)
		for tx := 0; tx < rc.W; tx += zrleTile {
			tw := min(zrleTile, rc.W-tx)
			tile, err := d.decodeTile(tw, th)
			if err != nil {
				return fmt.Errorf("tile %d,%d: %w", tx, ty, err)
			}
			for row := range th {
				for col := range tw {
					o := ((rc.Y+ty+row)*w + rc.X + tx + col) * 4
					c := tile[row*tw+col]
					fb[o], fb[o+1], fb[o+2], fb[o+3] = byte(c), byte(c>>8), byte(c>>16), 0
				}
			}
		}
	}
	if d.compressed.Len() != 0 {
		return fmt.Errorf("%d compressed bytes left after the rectangle", d.compressed.Len())
	}
	return nil
}

func (d *zrleDecoder) byte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(d.zr, b[:])
	return b[0], err
}

func (d *zrleDecoder) cpixels(n int) ([]uint32, error) {
	buf := make([]byte, 3*n)
	if _, err := io.ReadFull(d.zr, buf); err != nil {
		return nil, err
	}
	out := make([]uint32, n)
	for i := range out {
		out[i] = uint32(buf[i*3]) | uint32(buf[i*3+1])<<8 | uint32(buf[i*3+2])<<16
	}
	return out, nil
}

func (d *zrleDecoder) runLen(limit int) (int, error) {
	n := 1
	for {
		b, err := d.byte()
		if err != nil {
			return 0, err
		}
		n += int(b)
		if n > limit {
			return 0, fmt.Errorf("run of %d overflows the %d pixels left", n, limit)
		}
		if b != 255 {
			return n, nil
		}
	}
}

func (d *zrleDecoder) decodeTile(tw, th int) ([]uint32, error) {
	sub, err := d.byte()
	if err != nil {
		return nil, err
	}
	d.subs[sub]++
	size := tw * th
	switch {
	case sub == zrleRaw:
		return d.cpixels(size)
	case sub == zrleSolid:
		c, err := d.cpixels(1)
		if err != nil {
			return nil, err
		}
		out := make([]uint32, size)
		for i := range out {
			out[i] = c[0]
		}
		return out, nil
	case sub == zrleRLE:
		out := make([]uint32, 0, size)
		for len(out) < size {
			c, err := d.cpixels(1)
			if err != nil {
				return nil, err
			}
			n, err := d.runLen(size - len(out))
			if err != nil {
				return nil, err
			}
			for range n {
				out = append(out, c[0])
			}
		}
		return out, nil
	case sub >= 130:
		pal, err := d.cpixels(int(sub) - 128)
		if err != nil {
			return nil, err
		}
		out := make([]uint32, 0, size)
		for len(out) < size {
			b, err := d.byte()
			if err != nil {
				return nil, err
			}
			idx, n := int(b&0x7f), 1
			if idx >= len(pal) {
				return nil, fmt.Errorf("palette index %d outside palette of %d", idx, len(pal))
			}
			if b&0x80 != 0 {
				if n, err = d.runLen(size - len(out)); err != nil {
					return nil, err
				}
			}
			for range n {
				out = append(out, pal[idx])
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("subencoding %d is invalid or never emitted", sub)
}

func snapshot(fb []byte, fbW int, rc Rect) rectSnapshot {
	px := make([]byte, rc.W*rc.H*4)
	for row := range rc.H {
		copy(px[row*rc.W*4:(row+1)*rc.W*4], fb[((rc.Y+row)*fbW+rc.X)*4:])
	}
	return rectSnapshot{Rect: rc, Pixels: px}
}

func fillTile(fb []byte, fbW int, rc Rect, color func(x, y int) uint32) {
	for y := rc.Y; y < rc.Y+rc.H; y++ {
		for x := rc.X; x < rc.X+rc.W; x++ {
			c := color(x-rc.X, y-rc.Y)
			o := (y*fbW + x) * 4
			fb[o], fb[o+1], fb[o+2] = byte(c), byte(c>>8), byte(c>>16)
		}
	}
}

func zrlePipe(t *testing.T) (net.Conn, net.Conn) {
	t.Helper()
	srv, cli := net.Pipe()
	t.Cleanup(func() { _ = srv.Close(); _ = cli.Close() })
	return srv, cli
}

func zrleHandshake(t *testing.T, c net.Conn) {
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

func zrleSetEncodings(encs ...int32) []byte {
	b := []byte{msgSetEncodings, 0, 0, byte(len(encs))}
	for _, e := range encs {
		b = binary.BigEndian.AppendUint32(b, uint32(e))
	}
	return b
}

func zrleEncoderFor() *updateEncoder {
	e := newUpdateEncoder()
	e.useZRLE = true
	return e
}

// roundTrip encodes each update with one encoder and decodes it with one
// decoder, asserting the client framebuffer matches the server's after each.
func roundTrip(t *testing.T, fb []byte, w int, updates [][]Rect) *zrleDecoder {
	t.Helper()
	enc, dec := zrleEncoderFor(), newZRLEDecoder()
	client := make([]byte, len(fb))
	for i, rects := range updates {
		snaps := make([]rectSnapshot, len(rects))
		for j, rc := range rects {
			snaps[j] = snapshot(fb, w, rc)
		}
		msg := enc.encode(snaps, nativePixelFormat(), nil, true, zlib.BestSpeed)
		if err := dec.decodeUpdate(msg, client, w); err != nil {
			t.Fatalf("update %d: %v", i, err)
		}
		for _, rc := range rects {
			got := snapshot(client, w, rc)
			if want := snapshot(fb, w, rc); !bytes.Equal(got.Pixels, want.Pixels) {
				t.Fatalf("update %d rect %+v: decoded pixels differ", i, rc)
			}
		}
	}
	return dec
}

func TestZRLEPicksEachSubencoding(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	cases := []struct {
		name  string
		sub   func(byte) bool
		color func(x, y int) uint32
	}{
		{"solid", eq(zrleSolid), func(int, int) uint32 { return 0x336699 }},
		{"palette RLE", eq(zrleRLE + 20), func(x, y int) uint32 { return uint32((y*64+x)/30%20) * 0x030507 }},
		{"plain RLE", eq(zrleRLE), func(x, y int) uint32 { return uint32((y*64+x)/32) * 0x010203 }},
		{"raw for noise", eq(zrleRaw), func(int, int) uint32 { return rng.Uint32() & 0xffffff }},
		{"raw for short runs", eq(zrleRaw), func(x, y int) uint32 { return uint32((y*64+x)/2%4) * 0x404040 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fb := make([]byte, 64*64*4)
			fillTile(fb, 64, Rect{W: 64, H: 64}, tc.color)
			dec := roundTrip(t, fb, 64, [][]Rect{{{W: 64, H: 64}}})
			for sub := range dec.subs {
				if !tc.sub(sub) {
					t.Fatalf("subencodings %v, want only the %s one", dec.subs, tc.name)
				}
			}
		})
	}
}

func eq(want byte) func(byte) bool { return func(b byte) bool { return b == want } }

func TestZRLEPartialTiles(t *testing.T) {
	const w, h = 131, 70
	fb := make([]byte, w*h*4)
	fillTile(fb, w, Rect{W: w, H: h}, func(x, y int) uint32 { return uint32((x/32+y/8)%3) * 0x7f7f7f })
	dec := roundTrip(t, fb, w, [][]Rect{{{W: w, H: h}, {X: 1, Y: 1, W: 3, H: 5}, {X: 128, Y: 64, W: 3, H: 6}}})
	if dec.subs[zrleRLE+3] == 0 {
		t.Fatalf("subencodings %v, want palette RLE tiles", dec.subs)
	}
}

func TestZRLELongRunsSplitIntoContinuationBytes(t *testing.T) {
	fb := make([]byte, 64*64*4)
	for _, run := range []int{255, 256, 510, 511, 4096 - 3000} {
		fillTile(fb, 64, Rect{W: 64, H: 64}, func(x, y int) uint32 {
			if y*64+x < run {
				return 0xaa0000
			}
			if (y*64+x)%2 == 0 {
				return uint32(y*64 + x)
			}
			return 0x00bb00
		})
		roundTrip(t, fb, 64, [][]Rect{{{W: 64, H: 64}}})
	}
}

func TestZRLEStreamPersistsAcrossRectsAndUpdates(t *testing.T) {
	const w, h = 200, 150
	fb := make([]byte, w*h*4)
	fillTile(fb, w, Rect{W: w, H: h}, func(x, y int) uint32 { return uint32(x/10+y/10) * 0x050403 })
	rects := []Rect{{W: 100, H: 80}, {X: 100, W: 100, H: 80}, {Y: 80, W: w, H: 70}}

	enc := zrleEncoderFor()
	var payloads [][]byte
	for range 2 {
		snaps := make([]rectSnapshot, len(rects))
		for i, rc := range rects {
			snaps[i] = snapshot(fb, w, rc)
		}
		msg := enc.encode(snaps, nativePixelFormat(), nil, true, zlib.BestSpeed)
		off := 4
		for _, rc := range snaps {
			off += 12
			n := int(binary.BigEndian.Uint32(msg[off:]))
			payloads = append(payloads, bytes.Clone(msg[off+4:off+4+n]))
			off += 4 + n
			_ = rc
		}
	}
	if !bytes.HasPrefix(payloads[0], []byte{0x78}) {
		t.Fatalf("first rectangle does not open a zlib stream: % x", payloads[0][:2])
	}
	for i, p := range payloads[1:] {
		if _, err := zlib.NewReader(bytes.NewReader(p)); err == nil {
			t.Fatalf("rectangle %d restarts the zlib stream", i+1)
		}
	}
	dec := newZRLEDecoder()
	client := make([]byte, len(fb))
	for i, p := range payloads {
		if err := dec.decodeRect(zrleRect{rects[i%len(rects)], p}, client, w); err != nil {
			t.Fatalf("rectangle %d: %v", i, err)
		}
	}
	if !bytes.Equal(client, fb) {
		t.Fatal("decoded framebuffer differs")
	}
}

func TestZRLEOutputIsBoundedForNoise(t *testing.T) {
	const w, h = 300, 200
	rng := rand.New(rand.NewPCG(3, 4))
	fb := make([]byte, w*h*4)
	for i := range fb {
		fb[i] = byte(rng.Uint32())
	}
	msg := zrleEncoderFor().encode([]rectSnapshot{snapshot(fb, w, Rect{W: w, H: h})}, nativePixelFormat(), nil, true, zlib.BestSpeed)
	tiles := ((w + 63) / 64) * ((h + 63) / 64)
	if limit := 4 + 16 + w*h*3 + tiles + 1024; len(msg) > limit {
		t.Fatalf("noise encodes to %d bytes, want at most %d", len(msg), limit)
	}
}

func TestEncodeUpdateFallsBackToRawForNonNativeFormat(t *testing.T) {
	pf := nativePixelFormat()
	pf.BitsPerPixel, pf.Depth = 16, 16
	rects := []rectSnapshot{{Rect: Rect{W: 2, H: 1}, Pixels: make([]byte, 8)}}
	got := zrleEncoderFor().encode(rects, pf, nil, true, zlib.BestSpeed)
	if enc := int32(binary.BigEndian.Uint32(got[12:])); enc != encRaw {
		t.Fatalf("encoding = %d, want Raw", enc)
	}
}

func TestReadSetEncodingsFollowsClientPreference(t *testing.T) {
	for _, tc := range []struct {
		encs     []int32
		zrle, zl bool
	}{
		{[]int32{encZRLE, encZlib, encRaw}, true, true},
		{[]int32{encZlib, encZRLE, encRaw}, false, true},
		{[]int32{encZRLE, encRaw}, true, false},
		{[]int32{encRaw}, false, false},
	} {
		var buf bytes.Buffer
		buf.Write([]byte{0, 0, byte(len(tc.encs))})
		for _, e := range tc.encs {
			writeInt32(&buf, e)
		}
		s := NewFramebufferServer(&buf, 1, 1)
		s.useZRLE = true
		if err := s.readSetEncodings(); err != nil {
			t.Fatal(err)
		}
		if s.useZRLE != tc.zrle || s.useZlib != tc.zl {
			t.Fatalf("%v: zrle=%v zlib=%v, want %v %v", tc.encs, s.useZRLE, s.useZlib, tc.zrle, tc.zl)
		}
	}
}

func TestWritePumpSendsZRLEWhenPreferred(t *testing.T) {
	srv, cli := zrlePipe(t)
	s := NewFramebufferServer(srv, 64, 64)
	fb := make([]byte, 64*64*4)
	fillTile(fb, 64, Rect{W: 64, H: 64}, func(x, _ int) uint32 { return uint32(x / 8 * 0x102030) })
	s.PushBitmap(0, 0, 64, 64, 4, toBGRX(fb))
	go func() { _ = s.Serve(nil) }()
	zrleHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatal(err)
	}
	msg := zrleSetEncodings(encZRLE, encZlib, encRaw)
	msg = append(msg, msgFramebufferUpdateRequest, 0, 0, 0, 0, 0, 0, 64, 0, 64)
	go func() { _, _ = cli.Write(msg) }()

	head := make([]byte, 20)
	if _, err := io.ReadFull(cli, head); err != nil {
		t.Fatal(err)
	}
	if enc := int32(binary.BigEndian.Uint32(head[12:])); enc != encZRLE {
		t.Fatalf("encoding = %d, want ZRLE", enc)
	}
	body := make([]byte, binary.BigEndian.Uint32(head[16:]))
	if _, err := io.ReadFull(cli, body); err != nil {
		t.Fatal(err)
	}
	client := make([]byte, len(fb))
	if err := newZRLEDecoder().decodeUpdate(append(head, body...), client, 64); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(client, fb) {
		t.Fatal("decoded framebuffer differs")
	}
}

func toBGRX(rgbx []byte) []byte {
	out := make([]byte, len(rgbx))
	for i := 0; i+3 < len(rgbx); i += 4 {
		out[i], out[i+1], out[i+2] = rgbx[i+2], rgbx[i+1], rgbx[i]
	}
	return out
}

func FuzzZRLERoundTrip(f *testing.F) {
	f.Add(uint8(64), uint8(64), uint8(2), int64(1))
	f.Add(uint8(1), uint8(1), uint8(1), int64(2))
	f.Add(uint8(200), uint8(130), uint8(200), int64(3))
	f.Add(uint8(65), uint8(3), uint8(17), int64(4))
	f.Fuzz(func(t *testing.T, w, h, colors uint8, seed int64) {
		if w == 0 || h == 0 || colors == 0 {
			return
		}
		rng := rand.New(rand.NewPCG(uint64(seed), 0))
		palette := make([]uint32, colors)
		for i := range palette {
			palette[i] = rng.Uint32() & 0xffffff
		}
		fbW, fbH := int(w), int(h)
		fb := make([]byte, fbW*fbH*4)
		run, c := 0, palette[0]
		fillTile(fb, fbW, Rect{W: fbW, H: fbH}, func(int, int) uint32 {
			if run == 0 {
				run, c = 1+rng.IntN(300), palette[rng.IntN(len(palette))]
			}
			run--
			return c
		})
		split := 1 + rng.IntN(fbH)
		updates := [][]Rect{
			{{W: fbW, H: fbH}},
			{{W: fbW, H: split}, {Y: split, W: fbW, H: fbH - split}},
		}
		if split == fbH {
			updates[1] = updates[1][:1]
		}
		roundTrip(t, fb, fbW, updates)
	})
}

// inflateRects reads each rectangle's payload from one inflater, as a client
// does, and returns the inflated bytes per rectangle.
func inflateRects(t *testing.T, payloads [][]byte, sizes []int) [][]byte {
	t.Helper()
	var src bytes.Buffer
	var zr io.Reader
	out := make([][]byte, len(payloads))
	for i, p := range payloads {
		src.Write(p)
		if zr == nil {
			r, err := zlib.NewReader(&src)
			if err != nil {
				t.Fatal(err)
			}
			zr = r
		}
		out[i] = make([]byte, sizes[i])
		if _, err := io.ReadFull(zr, out[i]); err != nil {
			t.Fatalf("rectangle %d: %v", i, err)
		}
		if src.Len() != 0 {
			t.Fatalf("rectangle %d: %d compressed bytes left over", i, src.Len())
		}
	}
	return out
}

func TestZlibStreamFollowsLevelChangesWithoutRestarting(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	var sink bytes.Buffer
	s := zlibStream{dst: &sink}
	var payloads, want [][]byte
	var sizes []int
	sized := map[int]int{}
	for i, level := range []int{1, 1, 9, 9, 2, 6, 1} {
		p := make([]byte, 20000)
		for j := range p {
			p[j] = byte(rng.IntN(4) + i)
		}
		sink.Reset()
		if err := s.writeFlush(p, level); err != nil {
			t.Fatal(err)
		}
		if s.level != level {
			t.Fatalf("rectangle %d compressed at level %d, want %d", i, s.level, level)
		}
		payloads = append(payloads, bytes.Clone(sink.Bytes()))
		want = append(want, p)
		sizes = append(sizes, len(p))
		sized[level] += sink.Len()
	}
	for i, got := range inflateRects(t, payloads, sizes) {
		if !bytes.Equal(got, want[i]) {
			t.Fatalf("rectangle %d inflates to different bytes", i)
		}
	}
	if sized[9]/2 >= sized[1]/3 {
		t.Fatalf("level 9 (%d bytes for 2) does not beat level 1 (%d for 3)", sized[9], sized[1])
	}
}

type failingWriter struct{ after int }

func (w *failingWriter) Write(p []byte) (int, error) {
	if w.after < len(p) {
		n := max(w.after, 0)
		w.after = 0
		return n, errors.New("sink failed")
	}
	w.after -= len(p)
	return len(p), nil
}

func TestZRLEIsDroppedForTheConnectionAfterAFailedWrite(t *testing.T) {
	const w, h = 128, 64
	fb := make([]byte, w*h*4)
	fillTile(fb, w, Rect{W: w, H: h}, func(x, y int) uint32 { return uint32(x/8+y/4) * 0x030201 })
	full := Rect{W: w, H: h}

	enc := zrleEncoderFor()
	enc.zrle.zs.dst = &failingWriter{after: 3}
	for i := range 3 {
		msg := enc.encode([]rectSnapshot{snapshot(fb, w, full)}, nativePixelFormat(), nil, true, zlib.BestSpeed)
		if got := int32(binary.BigEndian.Uint32(msg[4+8:])); got != encZlib {
			t.Fatalf("update %d sent encoding %d after ZRLE failed, want Zlib", i, got)
		}
		n := int(binary.BigEndian.Uint32(msg[16:]))
		if len(msg) != 20+n {
			t.Fatalf("update %d: %d trailing bytes", i, len(msg)-20-n)
		}
	}
	if !enc.zrle.zs.broken {
		t.Fatal("the ZRLE stream should stay abandoned")
	}

	var sink bytes.Buffer
	s := zlibStream{dst: &failingWriter{after: 2}}
	if err := s.writeFlush([]byte("pixels"), 1); err == nil {
		t.Fatal("want the failed write reported")
	}
	s.dst = &sink
	if err := s.writeFlush([]byte("pixels"), 1); !errors.Is(err, errStreamBroken) || sink.Len() != 0 {
		t.Fatalf("a broken stream wrote again: err %v, %d bytes", err, sink.Len())
	}
}
