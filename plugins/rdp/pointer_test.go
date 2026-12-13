package rdp

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
)

type fastPathRecorder struct{ got [][]byte }

func (r *fastPathRecorder) RecvFastPath(_ byte, s []byte) { r.got = append(r.got, s) }

type cursorRecorder struct {
	seen []*rfb.Cursor
}

func (c *cursorRecorder) set(cur *rfb.Cursor) { c.seen = append(c.seen, cur) }

func (c *cursorRecorder) last(t *testing.T) *rfb.Cursor {
	t.Helper()
	if len(c.seen) == 0 {
		t.Fatal("no cursor was set")
	}
	return c.seen[len(c.seen)-1]
}

func fastPathUpdate(code, fragment byte, data []byte) []byte {
	out := []byte{code | fragment<<4}
	out = binary.LittleEndian.AppendUint16(out, uint16(len(data)))
	return append(out, data...)
}

// colorPointer builds TS_COLORPOINTERATTRIBUTE for a w x h pointer from
// top-down rows; pixels are packed by pack, and opaque marks AND=0.
func colorPointer(index, hx, hy, w, h, bpp int, pack func(x, y int) []byte, opaque func(x, y int) bool) []byte {
	xorStride := (w*bpp/8 + 1) / 2 * 2
	andStride := (w + 15) / 16 * 2
	xor := make([]byte, xorStride*h)
	and := make([]byte, andStride*h)
	for y := range h {
		row := h - 1 - y
		for x := range w {
			copy(xor[row*xorStride+x*bpp/8:], pack(x, y))
			if !opaque(x, y) {
				and[row*andStride+x/8] |= 0x80 >> uint(x%8)
			}
		}
	}
	b := binary.LittleEndian.AppendUint16(nil, uint16(index))
	for _, v := range []int{hx, hy, w, h, len(and), len(xor)} {
		b = binary.LittleEndian.AppendUint16(b, uint16(v))
	}
	b = append(b, xor...)
	return append(b, and...)
}

func newPointer(bpp int, attr []byte) []byte {
	return append(binary.LittleEndian.AppendUint16(nil, uint16(bpp)), attr...)
}

func pixelAt(c *rfb.Cursor, x, y int) [4]byte {
	o := (y*c.W + x) * 4
	return [4]byte(c.RGBA[o : o+4])
}

func TestPointerTapDecodesA32BitPointerAndPassesTheStreamOn(t *testing.T) {
	next, cursors := &fastPathRecorder{}, &cursorRecorder{}
	tap := newPointerTap(next, cursors.set)
	// Top-left red and opaque, everything else clear.
	attr := colorPointer(3, 1, 0, 2, 2, 32, func(x, y int) []byte {
		if x == 0 && y == 0 {
			return []byte{0, 0, 255, 255}
		}
		return []byte{0, 0, 0, 0}
	}, func(int, int) bool { return true })
	stream := fastPathUpdate(fpUpdateNewPointer, fpFragmentSingle, newPointer(32, attr))
	tap.RecvFastPath(0, stream)

	if len(next.got) != 1 || !bytes.Equal(next.got[0], stream) {
		t.Fatal("the fast-path bytes did not reach grdp unchanged")
	}
	c := cursors.last(t)
	if c.W != 2 || c.H != 2 || c.HotX != 1 || c.HotY != 0 {
		t.Fatalf("cursor = %dx%d hot (%d,%d), want 2x2 hot (1,0)", c.W, c.H, c.HotX, c.HotY)
	}
	if got := pixelAt(c, 0, 0); got != [4]byte{255, 0, 0, 255} {
		t.Fatalf("top-left = %v, want opaque red", got)
	}
	if got := pixelAt(c, 1, 1); got[3] != 0 {
		t.Fatalf("bottom-right = %v, want transparent", got)
	}
}

func TestPointerTapUsesTheAndMaskAndTheCache(t *testing.T) {
	cursors := &cursorRecorder{}
	tap := newPointerTap(&fastPathRecorder{}, cursors.set)
	// A 24 bpp I-beam column: x=0 opaque white, x=1 transparent black, x=2
	// AND=1 with colour (screen invert), drawn black and opaque.
	attr := colorPointer(5, 0, 1, 3, 2, 24, func(x, _ int) []byte {
		if x == 1 {
			return []byte{0, 0, 0}
		}
		return []byte{255, 255, 255}
	}, func(x, _ int) bool { return x == 0 })
	tap.RecvFastPath(0, fastPathUpdate(fpUpdateColorPointer, fpFragmentSingle, attr))
	c := cursors.last(t)
	if got := pixelAt(c, 0, 1); got != [4]byte{255, 255, 255, 255} {
		t.Fatalf("x=0 = %v, want opaque white", got)
	}
	if got := pixelAt(c, 1, 0); got[3] != 0 {
		t.Fatalf("x=1 = %v, want transparent", got)
	}
	if got := pixelAt(c, 2, 0); got != [4]byte{0, 0, 0, 255} {
		t.Fatalf("x=2 = %v, want an inverting pixel drawn opaque black", got)
	}

	tap.RecvFastPath(0, fastPathUpdate(fpUpdatePtrDefault, fpFragmentSingle, nil))
	if cursors.last(t) != nil {
		t.Fatal("the default pointer should restore the arrow (nil)")
	}
	tap.RecvFastPath(0, fastPathUpdate(fpUpdateCachedPtr, fpFragmentSingle, []byte{5, 0}))
	if cursors.last(t) != c {
		t.Fatal("the cached pointer was not reused")
	}
	tap.RecvFastPath(0, fastPathUpdate(fpUpdatePtrNull, fpFragmentSingle, nil))
	if hidden := cursors.last(t); hidden == nil || hidden.W != 0 {
		t.Fatalf("a null pointer should hide the cursor, got %+v", hidden)
	}
	n := len(cursors.seen)
	tap.RecvFastPath(0, fastPathUpdate(fpUpdateCachedPtr, fpFragmentSingle, []byte{9, 0}))
	if len(cursors.seen) != n {
		t.Fatal("an unknown cache slot changed the cursor")
	}
}

func TestPointerTapReassemblesFragments(t *testing.T) {
	cursors := &cursorRecorder{}
	tap := newPointerTap(&fastPathRecorder{}, cursors.set)
	attr := newPointer(24, colorPointer(0, 0, 0, 32, 32, 24, func(int, int) []byte {
		return []byte{1, 2, 3}
	}, func(int, int) bool { return true }))
	half := len(attr) / 2
	stream := fastPathUpdate(fpUpdateNewPointer, fpFragmentFirst, attr[:half])
	// A bitmap update between fragments must not disturb the pointer.
	stream = append(stream, fastPathUpdate(0x1, fpFragmentSingle, []byte{0, 0})...)
	tap.RecvFastPath(0, stream)
	if len(cursors.seen) != 0 {
		t.Fatal("a cursor was set before the last fragment")
	}
	tap.RecvFastPath(0, fastPathUpdate(fpUpdateNewPointer, fpFragmentLast, attr[half:]))
	if c := cursors.last(t); c.W != 32 || pixelAt(c, 31, 31) != [4]byte{3, 2, 1, 255} {
		t.Fatalf("reassembled cursor = %dx%d %v", c.W, c.H, pixelAt(c, 31, 31))
	}
}

func TestPointerTapIgnoresMalformedPointers(t *testing.T) {
	cursors := &cursorRecorder{}
	tap := newPointerTap(&fastPathRecorder{}, cursors.set)
	good := colorPointer(0, 0, 0, 2, 2, 24, func(int, int) []byte { return []byte{9, 9, 9} },
		func(int, int) bool { return true })
	huge := bytes.Clone(good)
	binary.LittleEndian.PutUint16(huge[6:], 4000)
	short := good[:len(good)-6]
	hotOutside := bytes.Clone(good)
	binary.LittleEndian.PutUint16(hotOutside[2:], 7)
	for name, update := range map[string][]byte{
		"too large":           fastPathUpdate(fpUpdateColorPointer, fpFragmentSingle, huge),
		"truncated":           fastPathUpdate(fpUpdateColorPointer, fpFragmentSingle, short),
		"hotspot outside":     fastPathUpdate(fpUpdateColorPointer, fpFragmentSingle, hotOutside),
		"palette depth":       fastPathUpdate(fpUpdateNewPointer, fpFragmentSingle, newPointer(8, good)),
		"size beyond payload": {fpUpdateNewPointer, 0xff, 0xff, 1, 2},
		"last without first":  fastPathUpdate(fpUpdateNewPointer, fpFragmentLast, newPointer(24, good)),
	} {
		tap.RecvFastPath(0, update)
		if len(cursors.seen) != 0 {
			t.Fatalf("%s: set a cursor %+v", name, cursors.seen[0])
		}
	}
}

func FuzzPointerTap(f *testing.F) {
	f.Add(fastPathUpdate(fpUpdateNewPointer, fpFragmentSingle, newPointer(32,
		colorPointer(1, 0, 0, 3, 3, 32, func(int, int) []byte { return []byte{1, 2, 3, 4} },
			func(int, int) bool { return true }))))
	f.Add(fastPathUpdate(fpUpdateLargePointer, fpFragmentSingle, []byte{32, 0, 0, 0}))
	f.Fuzz(func(t *testing.T, stream []byte) {
		tap := newPointerTap(&fastPathRecorder{}, func(c *rfb.Cursor) {
			if c != nil && len(c.RGBA) != c.W*c.H*4 {
				t.Fatalf("cursor %dx%d has %d bytes", c.W, c.H, len(c.RGBA))
			}
		})
		tap.RecvFastPath(0, stream)
	})
}

func TestPointerCacheStaysWithinItsByteBudget(t *testing.T) {
	cursors := &cursorRecorder{}
	tap := newPointerTap(&fastPathRecorder{}, cursors.set)
	large := func(index int) []byte {
		const side = maxPointerSide
		xor := bytes.Repeat([]byte{1, 2, 3, 255}, side*side)
		and := make([]byte, (side+15)/16*2*side)
		b := binary.LittleEndian.AppendUint16(nil, 32)
		for _, v := range []int{index, 0, 0, side, side} {
			b = binary.LittleEndian.AppendUint16(b, uint16(v))
		}
		b = binary.LittleEndian.AppendUint32(b, uint32(len(and)))
		b = binary.LittleEndian.AppendUint32(b, uint32(len(xor)))
		b = append(b, xor...)
		return append(b, and...)
	}
	for i := range maxPointerCache {
		payload := large(i)
		tap.pointer(fpUpdateLargePointer, payload)
	}
	if tap.cached > pointerCacheBytes {
		t.Fatalf("cache holds %d bytes, budget %d", tap.cached, pointerCacheBytes)
	}
	if len(tap.cache) == maxPointerCache {
		t.Fatal("no pointer was evicted")
	}
	if _, ok := tap.cache[0]; ok {
		t.Fatal("the oldest pointer should go first")
	}
	if _, ok := tap.cache[maxPointerCache-1]; !ok {
		t.Fatal("the newest pointer must stay cached")
	}
	sum := 0
	for _, c := range tap.cache {
		sum += len(c.RGBA)
	}
	if sum != tap.cached || len(tap.order) != len(tap.cache) {
		t.Fatalf("bookkeeping drifted: %d bytes in %d entries, counted %d bytes, %d in order", sum, len(tap.cache), tap.cached, len(tap.order))
	}
	n := len(cursors.seen)
	tap.pointer(fpUpdateCachedPtr, []byte{maxPointerCache - 1, 0})
	if len(cursors.seen) != n+1 {
		t.Fatal("a cached pointer within the budget was not reused")
	}
}
