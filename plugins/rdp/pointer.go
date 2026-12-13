package rdp

import (
	"bytes"
	"encoding/binary"

	"github.com/x90skysn3k/grdp/core"

	"github.com/charlesng35/shellcn/plugins/shared/rfb"
)

// Fast-path pointer updates (MS-RDPBCGR 2.2.9.1.2.1). grdp parses none of
// them, so the browser would keep the default arrow over every text field.
const (
	fpUpdatePtrNull      = 0x5
	fpUpdatePtrDefault   = 0x6
	fpUpdateColorPointer = 0x9
	fpUpdateCachedPtr    = 0xA
	fpUpdateNewPointer   = 0xB
	fpUpdateLargePointer = 0xC

	fpFragmentSingle = 0
	fpFragmentLast   = 1
	fpFragmentFirst  = 2
	fpCompressionUse = 2

	maxPointerSide  = 384
	maxPointerCache = 64
	// A host fills the cache, so its pixels are bounded by bytes, not slots.
	pointerCacheBytes = 4 << 20
)

// pointerTap reads pointer updates off the fast-path output stream and passes
// every byte on to grdp unchanged.
type pointerTap struct {
	next   core.FastPathListener
	cursor func(*rfb.Cursor)

	frag   bytes.Buffer
	fragOn bool
	cache  map[uint16]*rfb.Cursor
	order  []uint16
	cached int
}

func newPointerTap(next core.FastPathListener, cursor func(*rfb.Cursor)) *pointerTap {
	return &pointerTap{next: next, cursor: cursor, cache: map[uint16]*rfb.Cursor{}}
}

func (t *pointerTap) RecvFastPath(secFlag byte, s []byte) {
	t.scan(s)
	t.next.RecvFastPath(secFlag, s)
}

func (t *pointerTap) scan(s []byte) {
	for len(s) >= 3 {
		header := s[0]
		code, fragment, compression := header&0x0f, (header>>4)&0x3, header>>6
		s = s[1:]
		if compression == fpCompressionUse {
			if s[0] != 0 {
				return // bulk-compressed: grdp cannot decode the stream either
			}
			s = s[1:]
		}
		if len(s) < 2 {
			return
		}
		size := int(binary.LittleEndian.Uint16(s))
		s = s[2:]
		if size > len(s) {
			return
		}
		data := s[:size]
		s = s[size:]
		if !isPointerUpdate(code) {
			continue
		}
		switch fragment {
		case fpFragmentSingle:
			t.pointer(code, data)
		case fpFragmentFirst:
			t.frag.Reset()
			t.frag.Write(data)
			t.fragOn = true
		default:
			if !t.fragOn || t.frag.Len()+len(data) > maxPointerSide*maxPointerSide*5 {
				t.fragOn = false
				continue
			}
			t.frag.Write(data)
			if fragment == fpFragmentLast {
				t.fragOn = false
				t.pointer(code, t.frag.Bytes())
			}
		}
	}
}

func isPointerUpdate(code byte) bool {
	switch code {
	case fpUpdatePtrNull, fpUpdatePtrDefault, fpUpdateColorPointer, fpUpdateCachedPtr, fpUpdateNewPointer, fpUpdateLargePointer:
		return true
	}
	return false
}

func (t *pointerTap) pointer(code byte, data []byte) {
	switch code {
	case fpUpdatePtrNull:
		t.cursor(&rfb.Cursor{})
	case fpUpdatePtrDefault:
		t.cursor(nil)
	case fpUpdateCachedPtr:
		if len(data) >= 2 {
			if c, ok := t.cache[binary.LittleEndian.Uint16(data)]; ok {
				t.cursor(c)
			}
		}
	case fpUpdateColorPointer:
		t.shape(parsePointer(24, data, false))
	case fpUpdateNewPointer, fpUpdateLargePointer:
		if len(data) >= 2 {
			t.shape(parsePointer(int(binary.LittleEndian.Uint16(data)), data[2:], code == fpUpdateLargePointer))
		}
	}
}

func (t *pointerTap) shape(index uint16, c *rfb.Cursor) {
	if c == nil {
		return
	}
	if index < maxPointerCache {
		t.remember(index, c)
	}
	t.cursor(c)
}

// remember caches a pointer and evicts the oldest ones beyond the byte budget.
func (t *pointerTap) remember(index uint16, c *rfb.Cursor) {
	t.forget(index)
	t.cache[index] = c
	t.order = append(t.order, index)
	t.cached += len(c.RGBA)
	for t.cached > pointerCacheBytes && len(t.order) > 1 {
		t.forget(t.order[0])
	}
}

func (t *pointerTap) forget(index uint16) {
	old, ok := t.cache[index]
	if !ok {
		return
	}
	delete(t.cache, index)
	t.cached -= len(old.RGBA)
	for i, v := range t.order {
		if v == index {
			t.order = append(t.order[:i], t.order[i+1:]...)
			break
		}
	}
}

// parsePointer decodes TS_COLORPOINTERATTRIBUTE (or TS_LARGEPOINTERATTRIBUTE):
// an XOR bitmap and a 1-bpp AND mask, both bottom-up with rows padded to two
// bytes. Palette depths are not decoded.
func parsePointer(bpp int, b []byte, large bool) (uint16, *rfb.Cursor) {
	head := 14
	if large {
		head = 18
	}
	if len(b) < head {
		return 0, nil
	}
	le := binary.LittleEndian
	index := le.Uint16(b)
	hx, hy := int(le.Uint16(b[2:])), int(le.Uint16(b[4:]))
	w, h := int(le.Uint16(b[6:])), int(le.Uint16(b[8:]))
	var andLen, xorLen int
	if large {
		andLen, xorLen = int(le.Uint32(b[10:])), int(le.Uint32(b[14:]))
	} else {
		andLen, xorLen = int(le.Uint16(b[10:])), int(le.Uint16(b[12:]))
	}
	b = b[head:]
	if w == 0 || h == 0 {
		return index, &rfb.Cursor{}
	}
	if w > maxPointerSide || h > maxPointerSide || hx >= w || hy >= h {
		return 0, nil
	}
	pixel := bytesPerPointerPixel(bpp)
	xorStride := (w*pixel + 1) / 2 * 2
	andStride := (w + 15) / 16 * 2
	if pixel == 0 || xorLen < xorStride*h || len(b) < xorLen+andLen {
		return 0, nil
	}
	xor, and := b[:xorLen], b[xorLen:xorLen+andLen]
	hasAnd := andLen >= andStride*h

	c := &rfb.Cursor{W: w, H: h, HotX: hx, HotY: hy, RGBA: make([]byte, w*h*4)}
	alpha := false
	for y := 0; y < h; y++ {
		src := xor[(h-1-y)*xorStride:]
		for x := 0; x < w; x++ {
			r, g, bl, a := pointerPixel(bpp, src[x*pixel:])
			transparent := hasAnd && and[(h-1-y)*andStride+x/8]&(0x80>>uint(x%8)) != 0
			if bpp != 32 && transparent && r|g|bl != 0 {
				// AND=1 with colour inverts the screen; draw it black so the
				// I-beam stays visible on light backgrounds.
				r, g, bl, transparent = 0, 0, 0, false
			}
			o := (y*w + x) * 4
			c.RGBA[o], c.RGBA[o+1], c.RGBA[o+2] = r, g, bl
			switch {
			case bpp == 32:
				c.RGBA[o+3] = a
				alpha = alpha || a != 0
			case !transparent:
				c.RGBA[o+3] = 255
			}
		}
	}
	if bpp == 32 && !alpha {
		// Some servers send 32 bpp with no alpha at all; the AND mask decides.
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if !hasAnd || and[(h-1-y)*andStride+x/8]&(0x80>>uint(x%8)) == 0 {
					c.RGBA[(y*w+x)*4+3] = 255
				}
			}
		}
	}
	return index, c
}

func bytesPerPointerPixel(bpp int) int {
	switch bpp {
	case 15, 16:
		return 2
	case 24:
		return 3
	case 32:
		return 4
	}
	return 0
}

func pointerPixel(bpp int, p []byte) (r, g, b, a uint8) {
	switch bpp {
	case 32:
		return p[2], p[1], p[0], p[3]
	case 24:
		return p[2], p[1], p[0], 255
	case 16:
		v := binary.LittleEndian.Uint16(p)
		return uint8(v>>11) << 3, uint8(v>>5&0x3f) << 2, uint8(v&0x1f) << 3, 255
	default:
		v := binary.LittleEndian.Uint16(p)
		return uint8(v>>10&0x1f) << 3, uint8(v>>5&0x1f) << 3, uint8(v&0x1f) << 3, 255
	}
}
