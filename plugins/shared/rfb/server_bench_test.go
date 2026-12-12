package rfb

import (
	"compress/zlib"
	"io"
	"testing"
)

type discardRW struct{}

func (discardRW) Read([]byte) (int, error)    { return 0, io.EOF }
func (discardRW) Write(p []byte) (int, error) { return len(p), nil }

func benchFrame(w, h, bpp int) []byte {
	data := make([]byte, w*h*bpp)
	for i := range data {
		data[i] = byte(i * 31)
	}
	return data
}

// BenchmarkPushBitmap1080p measures converting a full 1080p 32bpp RDP frame
// into the backing framebuffer.
func BenchmarkPushBitmap1080p(b *testing.B) {
	s := NewFramebufferServer(discardRW{}, 1920, 1080)
	data := benchFrame(1920, 1080, 4)
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		s.PushBitmap(0, 0, 1920, 1080, 4, data)
	}
}

// BenchmarkPushBitmapTiles1080p measures the usual RDP shape: a 1080p frame
// delivered as 64x64 tiles.
func BenchmarkPushBitmapTiles1080p(b *testing.B) {
	s := NewFramebufferServer(discardRW{}, 1920, 1080)
	tile := benchFrame(64, 64, 4)
	b.SetBytes(1920 * 1080 * 4)
	b.ReportAllocs()
	for b.Loop() {
		for y := 0; y < 1080; y += 64 {
			for x := 0; x < 1920; x += 64 {
				s.PushBitmap(x, y, 64, 64, 4, tile)
			}
		}
		s.mu.Lock()
		s.dirty = s.dirty[:0]
		s.mu.Unlock()
	}
}

// BenchmarkFullUpdate1080p measures snapshotting and encoding one full-frame
// update, as the write pump does for every frame the browser requests.
func BenchmarkFullUpdate1080p(b *testing.B) {
	for _, zl := range []bool{false, true} {
		name := "raw"
		if zl {
			name = "zlib"
		}
		b.Run(name, func(b *testing.B) {
			s := NewFramebufferServer(discardRW{}, 1920, 1080)
			s.PushBitmap(0, 0, 1920, 1080, 4, benchFrame(1920, 1080, 4))
			enc := newUpdateEncoder()
			rects := []Rect{{X: 0, Y: 0, W: 1920, H: 1080}}
			b.SetBytes(1920 * 1080 * 4)
			b.ReportAllocs()
			var arena []byte
			for b.Loop() {
				s.mu.Lock()
				var update []rectSnapshot
				update, arena = s.snapshotInto(arena, rects)
				s.mu.Unlock()
				_ = enc.encode(update, nativePixelFormat(), nil, zl, zlib.BestSpeed)
			}
		})
	}
}
