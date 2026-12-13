package rfb

import "encoding/binary"

// encCursor is the RFB "Cursor" pseudo-encoding (-239).
const encCursor = -239

// arrowCursor is the default pointer noVNC renders when the host's own cursor
// can't be forwarded: 'X' white outline, '.' black fill, ' ' transparent.
// Hotspot is the tip at (0,0).
var arrowCursor = []string{
	"X           ",
	"XX          ",
	"X.X         ",
	"X..X        ",
	"X...X       ",
	"X....X      ",
	"X.....X     ",
	"X......X    ",
	"X.......X   ",
	"X........X  ",
	"X.........X ",
	"X.....XXXXX ",
	"X..X..X     ",
	"X.X X..X    ",
	"XX  X..X    ",
	"X    X..X   ",
	"     X..X   ",
	"      X..X  ",
	"      XXX   ",
}

// Cursor is a pointer image in RGBA, rows top to bottom, with the hotspot
// measured from the top left. A zero-size cursor hides the pointer.
type Cursor struct {
	W, H       int
	HotX, HotY int
	RGBA       []byte
}

// SetCursor replaces the pointer the browser draws; nil restores the default
// arrow. The change goes out with the next update the client asks for.
func (s *FramebufferServer) SetCursor(c *Cursor) {
	if c != nil && (c.W < 0 || c.H < 0 || len(c.RGBA) < c.W*c.H*4) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cursor = c
	s.cursorSent = false
	s.cond.Signal()
}

// encodeCursorRect builds a FramebufferUpdate rectangle carrying the cursor in
// the client's pixel format: the rect header, the colour pixels, then the 1-bpp
// transparency mask (1 = opaque, MSB first, scanline-padded).
func encodeCursorRect(pf PixelFormat, c *Cursor) []byte {
	if c == nil {
		c = defaultCursor
	}
	bpp := int(pf.BitsPerPixel) / 8
	if bpp == 0 {
		bpp = 4
	}
	hdr := make([]byte, 12)
	binary.BigEndian.PutUint16(hdr[0:], uint16(c.HotX))
	binary.BigEndian.PutUint16(hdr[2:], uint16(c.HotY))
	binary.BigEndian.PutUint16(hdr[4:], uint16(c.W))
	binary.BigEndian.PutUint16(hdr[6:], uint16(c.H))
	enc := int32(encCursor)
	binary.BigEndian.PutUint32(hdr[8:], uint32(enc))
	scanline := (c.W + 7) / 8
	out := make([]byte, 0, len(hdr)+c.W*c.H*bpp+scanline*c.H)
	out = append(out, hdr...)
	for i := 0; i < c.W*c.H; i++ {
		px := c.RGBA[i*4:]
		out = appendPixel(out, pf, [3]uint8{px[0], px[1], px[2]}, bpp)
	}
	for y := 0; y < c.H; y++ {
		row := make([]byte, scanline)
		for x := 0; x < c.W; x++ {
			if c.RGBA[(y*c.W+x)*4+3] >= 128 {
				row[x/8] |= 0x80 >> uint(x%8)
			}
		}
		out = append(out, row...)
	}
	return out
}

var defaultCursor = arrow()

func arrow() *Cursor {
	w, h := cursorSize()
	c := &Cursor{W: w, H: h, RGBA: make([]byte, w*h*4)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px := c.RGBA[(y*w+x)*4:]
			switch cursorAt(x, y) {
			case 'X':
				px[0], px[1], px[2], px[3] = 255, 255, 255, 255
			case '.':
				px[3] = 255
			}
		}
	}
	return c
}

func cursorSize() (w, h int) {
	h = len(arrowCursor)
	for _, r := range arrowCursor {
		if len(r) > w {
			w = len(r)
		}
	}
	return w, h
}

func cursorAt(x, y int) byte {
	if y < 0 || y >= len(arrowCursor) {
		return ' '
	}
	r := arrowCursor[y]
	if x < 0 || x >= len(r) {
		return ' '
	}
	return r[x]
}
