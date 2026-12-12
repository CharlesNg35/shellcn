package rfb

import (
	"encoding/binary"
	"io"
	"math/rand/v2"
	"net"
	"testing"
)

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

// desktopFrame approximates a 1080p desktop: a flat background, a title bar,
// a terminal of anti-aliased text, a gradient panel and a noisy video region.
func desktopFrame(w, h int, seed uint64) []byte {
	rng := rand.New(rand.NewPCG(seed, 7))
	fb := make([]byte, w*h*4)
	fillTile(fb, w, Rect{W: w, H: h}, func(int, int) uint32 { return 0x5a3d2b })
	fillTile(fb, w, Rect{X: 40, Y: 40, W: 1100, H: 28}, func(int, int) uint32 { return 0xd0d0d0 })
	shades := []uint32{0x1e1e1e, 0x3c3c3c, 0x7a7a7a, 0xb4b4b4, 0xe6e6e6, 0x5fd75f, 0x87afff}
	fillTile(fb, w, Rect{X: 40, Y: 68, W: 1100, H: 700}, func(x, y int) uint32 {
		line, col := y/16, x/9
		if (line*131+col*7)%11 < 3 || x%9 == 8 || y%16 > 12 {
			return shades[0]
		}
		return shades[(x*x+y*3+line)%len(shades)]
	})
	fillTile(fb, w, Rect{X: 1180, Y: 40, W: 700, H: 400}, func(x, y int) uint32 {
		return uint32(x*255/700) | uint32(y*255/400)<<8 | 0x80<<16
	})
	fillTile(fb, w, Rect{X: 1180, Y: 480, W: 640, H: 360}, func(x, y int) uint32 {
		base := uint32((x/4+y/4)%200) * 0x010101
		return base ^ (rng.Uint32() & 0x0f0f0f)
	})
	return fb
}

func BenchmarkUpdateEncoding1080p(b *testing.B) {
	const w, h = 1920, 1080
	fb := desktopFrame(w, h, 1)
	rects := []rectSnapshot{snapshot(fb, w, Rect{W: w, H: h})}
	for _, tc := range []struct {
		name string
		zrle bool
	}{{"zlib", false}, {"zrle", true}} {
		b.Run(tc.name, func(b *testing.B) {
			enc := newUpdateEncoder()
			enc.useZRLE = tc.zrle
			b.SetBytes(w * h * 4)
			b.ReportAllocs()
			var n int
			for b.Loop() {
				n = len(enc.encode(rects, nativePixelFormat(), nil, true, 2))
			}
			b.ReportMetric(float64(n), "wire-bytes")
		})
	}
}
