package rfb

import "compress/zlib"

const (
	encZRLE = 16

	zrleTile = 64
	// zrlePaletteMax is the largest palette ZRLE can express (subencodings
	// 130..255 carry 2..127 entries).
	zrlePaletteMax = 127
	zrleHashSlots  = 256
	// zrleReadCost weighs, in wire bytes, each separate inflate the browser's
	// ZRLE decoder performs: it inflates every run and palette index on its
	// own, so a tile of short runs can cost more to paint than a raw tile
	// inflated in one read. Packed palettes read one byte at a time and never
	// beat raw under this weight, so they are not emitted.
	zrleReadCost = 24
)

// ZRLE tile subencodings; palette RLE is zrleRLE plus the palette size.
const (
	zrleRaw   = 0
	zrleSolid = 1
	zrleRLE   = 128
)

// zrleEncoder writes ZRLE rectangles for the native pixel format, whose
// CPIXELs are the three R,G,B bytes. One zlib stream spans the connection, so
// it must only ever see this client's rectangles in send order.
type zrleEncoder struct {
	zw   *zlib.Writer
	sink sliceWriter
	raw  []byte
	tile [zrleTile * zrleTile]uint32
	pal  tilePalette
}

type sliceWriter struct{ b []byte }

func (w *sliceWriter) Write(p []byte) (int, error) {
	w.b = append(w.b, p...)
	return len(p), nil
}

// appendRect appends the 4-byte length and the compressed tile stream of one
// rectangle. The first call fixes the compression level for the stream's life.
func (e *zrleEncoder) appendRect(out []byte, rc rectSnapshot, level int) ([]byte, error) {
	e.raw = appendZRLETiles(e.raw[:0], rc, &e.tile, &e.pal)
	lenAt := len(out)
	e.sink.b = append(out, 0, 0, 0, 0)
	if e.zw == nil {
		if level < zlib.NoCompression || level > zlib.BestCompression {
			level = zlib.BestSpeed
		}
		zw, err := zlib.NewWriterLevel(&e.sink, level)
		if err != nil {
			return out, err
		}
		e.zw = zw
	}
	if _, err := e.zw.Write(e.raw); err != nil {
		return out, err
	}
	if err := e.zw.Flush(); err != nil {
		return out, err
	}
	out, e.sink.b = e.sink.b, nil
	n := len(out) - lenAt - 4
	out[lenAt], out[lenAt+1], out[lenAt+2], out[lenAt+3] = byte(n>>24), byte(n>>16), byte(n>>8), byte(n)
	return out, nil
}

func appendZRLETiles(out []byte, rc rectSnapshot, tile *[zrleTile * zrleTile]uint32, pal *tilePalette) []byte {
	for ty := 0; ty < rc.H; ty += zrleTile {
		th := min(zrleTile, rc.H-ty)
		for tx := 0; tx < rc.W; tx += zrleTile {
			tw := min(zrleTile, rc.W-tx)
			px := tile[:tw*th]
			for row := range th {
				src := rc.Pixels[((ty+row)*rc.W+tx)*4:]
				dst := px[row*tw : (row+1)*tw]
				for i := range dst {
					p := src[i*4 : i*4+3]
					dst[i] = uint32(p[0]) | uint32(p[1])<<8 | uint32(p[2])<<16
				}
			}
			out = appendZRLETile(out, px, pal)
		}
	}
	return out
}

// appendZRLETile emits a tile as solid, palette RLE, plain RLE or raw,
// whichever costs least in bytes plus weighted decoder reads.
func appendZRLETile(out []byte, px []uint32, pal *tilePalette) []byte {
	pal.reset()
	runs, lenBytes, longLenBytes := 0, 0, 0
	for start, n := 0, 0; start < len(px); start += n {
		n = runLength(px[start:])
		pal.add(px[start])
		runs++
		lenBytes += rleLenBytes(n)
		if n > 1 {
			longLenBytes += rleLenBytes(n)
		}
	}
	size := len(pal.colors)
	if !pal.overflow && size == 1 {
		return appendCPixel(append(out, zrleSolid), pal.colors[0])
	}

	best, sub := 3*len(px)+zrleReadCost, byte(zrleRaw)
	if c := 3*runs + lenBytes + zrleReadCost*(runs+lenBytes); c < best {
		best, sub = c, zrleRLE
	}
	if !pal.overflow {
		if c := 3*size + runs + longLenBytes + zrleReadCost*(1+runs+longLenBytes); c < best {
			sub = byte(zrleRLE + size)
		}
	}

	out = append(out, sub)
	switch sub {
	case zrleRaw:
		for _, c := range px {
			out = appendCPixel(out, c)
		}
	case zrleRLE:
		for start, n := 0, 0; start < len(px); start += n {
			n = runLength(px[start:])
			out = appendRLELen(appendCPixel(out, px[start]), n)
		}
	default:
		out = pal.appendColors(out)
		for start, n := 0, 0; start < len(px); start += n {
			n = runLength(px[start:])
			idx := byte(pal.lookup(px[start]))
			if n == 1 {
				out = append(out, idx)
			} else {
				out = appendRLELen(append(out, idx|0x80), n)
			}
		}
	}
	return out
}

func runLength(px []uint32) int {
	n := 1
	for n < len(px) && px[n] == px[0] {
		n++
	}
	return n
}

// appendRLELen writes length-1 as a sum of bytes, each 255 except the last.
func appendRLELen(out []byte, length int) []byte {
	length--
	for ; length >= 255; length -= 255 {
		out = append(out, 255)
	}
	return append(out, byte(length))
}

func rleLenBytes(length int) int {
	return (length-1)/255 + 1
}

func appendCPixel(out []byte, c uint32) []byte {
	return append(out, byte(c), byte(c>>8), byte(c>>16))
}

// tilePalette is an open-addressed colour→index table sized for one tile; it
// stops growing past zrlePaletteMax colours and then reports overflow.
type tilePalette struct {
	colors   []uint32
	overflow bool
	keys     [zrleHashSlots]uint32
	slots    [zrleHashSlots]uint8 // palette index + 1; 0 marks an empty slot
	last     uint32
	lastIdx  int
}

func (p *tilePalette) reset() {
	p.colors = p.colors[:0]
	p.overflow = false
	p.slots = [zrleHashSlots]uint8{}
	p.lastIdx = -1
}

func (p *tilePalette) add(c uint32) {
	if p.overflow {
		return
	}
	if p.lookup(c) >= 0 {
		return
	}
	if len(p.colors) == zrlePaletteMax {
		p.overflow = true
		return
	}
	for h := hashColor(c); ; h = (h + 1) % zrleHashSlots {
		if p.slots[h] == 0 {
			p.keys[h] = c
			p.colors = append(p.colors, c)
			p.slots[h] = uint8(len(p.colors))
			p.last, p.lastIdx = c, len(p.colors)-1
			return
		}
	}
}

func (p *tilePalette) lookup(c uint32) int {
	if p.lastIdx >= 0 && p.last == c {
		return p.lastIdx
	}
	for h := hashColor(c); p.slots[h] != 0; h = (h + 1) % zrleHashSlots {
		if p.keys[h] == c {
			p.last, p.lastIdx = c, int(p.slots[h])-1
			return p.lastIdx
		}
	}
	return -1
}

func (p *tilePalette) appendColors(out []byte) []byte {
	for _, c := range p.colors {
		out = appendCPixel(out, c)
	}
	return out
}

func hashColor(c uint32) uint32 {
	return (c * 0x9e3779b1) >> 24
}
