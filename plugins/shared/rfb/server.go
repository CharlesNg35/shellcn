package rfb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// RFB client→server message types.
const (
	msgSetPixelFormat           = 0
	msgSetEncodings             = 2
	msgFramebufferUpdateRequest = 3
	msgKeyEvent                 = 4
	msgPointerEvent             = 5
	msgClientCutText            = 6
	msgQEMU                     = 255

	qemuExtendedKeyEvent = 0
)

const (
	encRaw  = 0
	encZlib = 6

	pseudoEncodingCompressLevel9 = -247
	pseudoEncodingCompressLevel0 = -256
	pseudoEncodingQEMUKeyEvent   = -258
)

const (
	// maxCutText caps the browser's clipboard text; longer text is discarded.
	maxCutText = 1 << 20
	// maxDirtyRects bounds pending damage while the client is slow; beyond it
	// the regions collapse into their bounding box.
	maxDirtyRects = 256
)

// InputSink receives the browser's input events, translated by the consuming
// plugin (e.g. RDP) into its own protocol.
type InputSink interface {
	KeyEvent(down bool, keysym uint32)
	PointerEvent(buttonMask uint8, x, y int)
}

// ScancodeSink is an InputSink that also accepts physical keys. When the sink
// implements it the server advertises the QEMU extended key event, and noVNC
// sends XT scancodes (bit 7 marks an 0xE0-prefixed key) alongside keysyms.
type ScancodeSink interface {
	ScancodeEvent(down bool, keysym, keycode uint32)
}

// ClipboardSink receives text the browser places on the remote clipboard.
type ClipboardSink interface {
	ClientCutText(text string)
}

// Rect is a framebuffer region in pixels.
type Rect struct{ X, Y, W, H int }

// PixelFormat mirrors the 16-byte RFB true-color pixel-format structure.
type PixelFormat struct {
	BitsPerPixel uint8
	Depth        uint8
	BigEndian    bool
	TrueColor    bool
	RedMax       uint16
	GreenMax     uint16
	BlueMax      uint16
	RedShift     uint8
	GreenShift   uint8
	BlueShift    uint8
}

// nativePixelFormat is the format the backing framebuffer is stored in and the
// one advertised in ServerInit: 32bpp little-endian, red in the low byte. This
// matches noVNC's preferred 24-bit true-colour format, so Raw updates can copy
// rows without repacking each pixel.
func nativePixelFormat() PixelFormat {
	return PixelFormat{
		BitsPerPixel: 32, Depth: 24, TrueColor: true,
		RedMax: 255, GreenMax: 255, BlueMax: 255,
		RedShift: 0, GreenShift: 8, BlueShift: 16,
	}
}

func (pf PixelFormat) marshal() []byte {
	b := make([]byte, 16)
	b[0], b[1] = pf.BitsPerPixel, pf.Depth
	if pf.BigEndian {
		b[2] = 1
	}
	if pf.TrueColor {
		b[3] = 1
	}
	binary.BigEndian.PutUint16(b[4:], pf.RedMax)
	binary.BigEndian.PutUint16(b[6:], pf.GreenMax)
	binary.BigEndian.PutUint16(b[8:], pf.BlueMax)
	b[10], b[11], b[12] = pf.RedShift, pf.GreenShift, pf.BlueShift
	return b
}

func parsePixelFormat(b []byte) PixelFormat {
	return PixelFormat{
		BitsPerPixel: b[0], Depth: b[1], BigEndian: b[2] != 0, TrueColor: b[3] != 0,
		RedMax: binary.BigEndian.Uint16(b[4:]), GreenMax: binary.BigEndian.Uint16(b[6:]), BlueMax: binary.BigEndian.Uint16(b[8:]),
		RedShift: b[10], GreenShift: b[11], BlueShift: b[12],
	}
}

// FramebufferServer renders a synthetic RFB session to the browser. A protocol
// plugin (RDP) feeds decoded bitmaps via PushBitmap and receives input through
// an InputSink. Updates are coalesced and flushed only when the client has an
// outstanding FramebufferUpdateRequest, as the RFB protocol requires.
type FramebufferServer struct {
	rw     io.ReadWriter
	width  int
	height int
	sink   InputSink

	mu         sync.Mutex
	cond       *sync.Cond
	clientPF   PixelFormat
	fb         []byte // width*height*4, native RGBX32
	dirty      []Rect
	requested  bool
	full       bool
	closed     bool
	useZlib    bool
	useZRLE    bool // ZRLE precedes Zlib in the client's preference order
	zlibLevel  int
	wantCursor bool // client advertised the Cursor pseudo-encoding
	cursorSent bool
	cursor     *Cursor
	wantQEMU   bool // client advertised the QEMU extended key event
	qemuSent   bool

	wantExtSize     bool // client advertised ExtendedDesktopSize
	wantDesktopSize bool
	extSizeSent     bool
	sizeReply       *sizeReply

	extClip    bool    // client speaks Extended Clipboard and the sink takes text
	remoteText *string // remote clipboard text awaiting the client's request
	served     bool    // Serve has set the sink
	outbox     [][]byte
}

// NewFramebufferServer creates a server for a width×height desktop writing to rw.
func NewFramebufferServer(rw io.ReadWriter, width, height int) *FramebufferServer {
	s := &FramebufferServer{
		rw: rw, width: width, height: height,
		clientPF:  nativePixelFormat(),
		fb:        make([]byte, width*height*4),
		zlibLevel: zlib.BestSpeed,
	}
	s.cond = sync.NewCond(&s.mu)
	return s
}

// Serve performs the gateway handshake, sends ServerInit, then runs the read and
// write pumps until the client disconnects or an error occurs.
func (s *FramebufferServer) Serve(sink InputSink) error {
	s.mu.Lock()
	s.sink = sink
	s.served = true
	if s.remoteText != nil {
		s.offerRemoteTextLocked()
	}
	s.mu.Unlock()
	if err := ServerHandshakeNone(s.rw); err != nil {
		return err
	}
	if err := s.writeServerInit(); err != nil {
		return err
	}
	done := make(chan struct{})
	plugin.Go("rfb write pump", func() { s.writePump(done) })
	err := s.readLoop()
	s.close()
	<-done
	return err
}

func (s *FramebufferServer) writeServerInit() error {
	name := []byte("ShellCN")
	buf := make([]byte, 0, 24+len(name))
	hdr := make([]byte, 8)
	binary.BigEndian.PutUint16(hdr[0:], uint16(s.width))
	binary.BigEndian.PutUint16(hdr[2:], uint16(s.height))
	buf = append(buf, hdr[0:4]...)
	buf = append(buf, nativePixelFormat().marshal()...)
	nl := make([]byte, 4)
	binary.BigEndian.PutUint32(nl, uint32(len(name)))
	buf = append(buf, nl...)
	buf = append(buf, name...)
	_, err := s.rw.Write(buf)
	return err
}

// PushBitmap copies a decoded rectangle into the backing framebuffer (converting
// from the source bytes-per-pixel) and marks it dirty. grdp's bitmap decoders
// already emit top-down rows — they un-flip RDP's bottom-up wire format during
// decode — so a source row maps straight to the destination row.
func (s *FramebufferServer) PushBitmap(x, y, w, h, srcBytesPerPixel int, data []byte) {
	s.PushPixels(x, y, w, h, w, srcBytesPerPixel, data)
}

// PushPixels is PushBitmap for a source whose rows are stride pixels wide, of
// which only the first w are visible (RDP pads bitmap widths).
func (s *FramebufferServer) PushPixels(x, y, w, h, stride, srcBytesPerPixel int, data []byte) {
	if w <= 0 || h <= 0 || stride < w || srcBytesPerPixel <= 0 {
		return
	}
	convert := pixelConverter(srcBytesPerPixel)
	srcRow := stride * srcBytesPerPixel
	s.mu.Lock()
	defer s.mu.Unlock()
	rc, ok := clipRect(Rect{X: x, Y: y, W: w, H: h}, s.width, s.height)
	if !ok {
		return
	}
	for dy := rc.Y; dy < rc.Y+rc.H; dy++ {
		si := (dy-y)*srcRow + (rc.X-x)*srcBytesPerPixel
		n := rc.W
		if avail := (len(data) - si) / srcBytesPerPixel; avail < n {
			if avail <= 0 {
				break
			}
			n = avail
		}
		di := (dy*s.width + rc.X) * 4
		convert(s.fb[di:di+n*4], data[si:si+n*srcBytesPerPixel])
	}
	s.markDirtyLocked(rc)
}

func (s *FramebufferServer) markDirtyLocked(rc Rect) {
	if len(s.dirty) >= maxDirtyRects {
		box := boundingBox(s.dirty)
		s.dirty = append(s.dirty[:0], boundingBox([]Rect{box, rc}))
	} else {
		s.dirty = append(s.dirty, rc)
	}
	s.cond.Signal()
}

// pixelConverter returns a row converter from the source format to the native
// RGBX32 framebuffer layout.
func pixelConverter(bpp int) func(dst, src []byte) {
	switch bpp {
	case 4:
		return convertBGRX32
	case 3:
		return convertBGR24
	case 2:
		return convertRGB565
	default:
		return func(dst, src []byte) {
			for i := 0; i < len(dst)/4 && i*bpp < len(src); i++ {
				v := src[i*bpp]
				dst[i*4], dst[i*4+1], dst[i*4+2], dst[i*4+3] = v, v, v, 0
			}
		}
	}
}

// convertBGRX32 swaps red and blue two pixels at a time.
func convertBGRX32(dst, src []byte) {
	n := min(len(dst), len(src)) / 4
	dst, src = dst[:n*4], src[:n*4]
	i := 0
	for ; i+8 <= len(src); i += 8 {
		v := binary.LittleEndian.Uint64(src[i:])
		binary.LittleEndian.PutUint64(dst[i:], (v>>16)&0x000000ff000000ff|v&0x0000ff000000ff00|(v&0x000000ff000000ff)<<16)
	}
	if i < len(src) {
		v := binary.LittleEndian.Uint32(src[i:])
		binary.LittleEndian.PutUint32(dst[i:], (v>>16)&0xff|v&0xff00|(v&0xff)<<16)
	}
}

func convertBGR24(dst, src []byte) {
	n := min(len(dst)/4, len(src)/3)
	for i := 0; i < n; i++ {
		d, s := dst[i*4:i*4+4], src[i*3:i*3+3]
		d[0], d[1], d[2], d[3] = s[2], s[1], s[0], 0
	}
}

func convertRGB565(dst, src []byte) {
	n := min(len(dst)/4, len(src)/2)
	for i := 0; i < n; i++ {
		v := binary.LittleEndian.Uint16(src[i*2:])
		d := dst[i*4 : i*4+4]
		d[0], d[1], d[2], d[3] = uint8((v>>11)&0x1f)<<3, uint8((v>>5)&0x3f)<<2, uint8(v&0x1f)<<3, 0
	}
}

func (s *FramebufferServer) readLoop() error {
	header := make([]byte, 1)
	for {
		if _, err := io.ReadFull(s.rw, header); err != nil {
			return ignoreEOF(err)
		}
		var err error
		switch header[0] {
		case msgSetPixelFormat:
			err = s.readSetPixelFormat()
		case msgSetEncodings:
			err = s.readSetEncodings()
		case msgFramebufferUpdateRequest:
			err = s.readUpdateRequest()
		case msgKeyEvent:
			err = s.readKeyEvent()
		case msgPointerEvent:
			err = s.readPointerEvent()
		case msgClientCutText:
			err = s.readClientCutText()
		case msgQEMU:
			err = s.readQEMUMessage()
		case msgSetDesktopSize:
			err = s.readSetDesktopSize()
		default:
			err = fmt.Errorf("unknown rfb client message %d", header[0])
		}
		if err != nil {
			return ignoreEOF(err)
		}
	}
}

func (s *FramebufferServer) readSetPixelFormat() error {
	buf := make([]byte, 19) // 3 padding + 16 pixel-format
	if _, err := io.ReadFull(s.rw, buf); err != nil {
		return err
	}
	pf := parsePixelFormat(buf[3:])
	s.mu.Lock()
	s.clientPF = pf
	s.mu.Unlock()
	return nil
}

func (s *FramebufferServer) readSetEncodings() error {
	head := make([]byte, 3) // 1 padding + 2 count
	if _, err := io.ReadFull(s.rw, head); err != nil {
		return err
	}
	n := int(binary.BigEndian.Uint16(head[1:]))
	if n == 0 {
		return nil
	}
	body := make([]byte, n*4)
	if _, err := io.ReadFull(s.rw, body); err != nil {
		return err
	}
	s.mu.Lock()
	s.useZlib = false
	s.useZRLE = false
	for i := 0; i < n; i++ {
		enc := int32(binary.BigEndian.Uint32(body[i*4:]))
		switch {
		case enc == encCursor:
			s.wantCursor = true
		case enc == pseudoEncodingQEMUKeyEvent:
			_, s.wantQEMU = s.sink.(ScancodeSink)
		case enc == encZlib:
			s.useZlib = true
		case enc >= pseudoEncodingCompressLevel0 && enc <= pseudoEncodingCompressLevel9:
			s.zlibLevel = int(enc - pseudoEncodingCompressLevel0)
		case enc == encZRLE:
			s.useZRLE = !s.useZlib
		case enc == encExtendedDesktopSize:
			s.wantExtSize = true
		case enc == encDesktopSize:
			s.wantDesktopSize = true
		case enc == pseudoEncodingExtendedClipboard:
			s.enableExtendedClipboardLocked()
		}
	}
	s.mu.Unlock()
	return nil
}

func (s *FramebufferServer) readUpdateRequest() error {
	buf := make([]byte, 9) // incremental + x + y + w + h
	if _, err := io.ReadFull(s.rw, buf); err != nil {
		return err
	}
	incremental := buf[0] != 0
	s.mu.Lock()
	s.requested = true
	if !incremental {
		s.full = true
	}
	s.cond.Signal()
	s.mu.Unlock()
	return nil
}

func (s *FramebufferServer) readKeyEvent() error {
	buf := make([]byte, 7) // down-flag + 2 padding + 4 keysym
	if _, err := io.ReadFull(s.rw, buf); err != nil {
		return err
	}
	if s.sink != nil {
		s.sink.KeyEvent(buf[0] != 0, binary.BigEndian.Uint32(buf[3:]))
	}
	return nil
}

func (s *FramebufferServer) readPointerEvent() error {
	buf := make([]byte, 5) // button-mask + 2 x + 2 y
	if _, err := io.ReadFull(s.rw, buf); err != nil {
		return err
	}
	if s.sink != nil {
		s.sink.PointerEvent(buf[0], int(binary.BigEndian.Uint16(buf[1:])), int(binary.BigEndian.Uint16(buf[3:])))
	}
	return nil
}

func (s *FramebufferServer) readClientCutText() error {
	head := make([]byte, 7) // 3 padding + 4 length
	if _, err := io.ReadFull(s.rw, head); err != nil {
		return err
	}
	n := int64(int32(binary.BigEndian.Uint32(head[3:])))
	if n < 0 {
		return s.readExtendedCutText(-n)
	}
	if n > maxCutText {
		_, err := io.CopyN(io.Discard, s.rw, n)
		return err
	}
	text := make([]byte, n)
	if _, err := io.ReadFull(s.rw, text); err != nil {
		return err
	}
	if cb, ok := s.sink.(ClipboardSink); ok && n > 0 {
		cb.ClientCutText(latin1(text))
	}
	return nil
}

// latin1 decodes RFB cut text, which the protocol defines as ISO 8859-1.
func latin1(b []byte) string {
	runes := make([]rune, len(b))
	for i, c := range b {
		runes[i] = rune(c)
	}
	return string(runes)
}

func (s *FramebufferServer) readQEMUMessage() error {
	sub := make([]byte, 1)
	if _, err := io.ReadFull(s.rw, sub); err != nil {
		return err
	}
	if sub[0] != qemuExtendedKeyEvent {
		return fmt.Errorf("unsupported qemu client message %d", sub[0])
	}
	buf := make([]byte, 10) // 2 down-flag + 4 keysym + 4 keycode
	if _, err := io.ReadFull(s.rw, buf); err != nil {
		return err
	}
	down := binary.BigEndian.Uint16(buf[0:]) != 0
	keysym := binary.BigEndian.Uint32(buf[2:])
	keycode := binary.BigEndian.Uint32(buf[6:])
	if sc, ok := s.sink.(ScancodeSink); ok {
		sc.ScancodeEvent(down, keysym, keycode)
	} else if s.sink != nil {
		s.sink.KeyEvent(down, keysym)
	}
	return nil
}

func (s *FramebufferServer) writePump(done chan<- struct{}) {
	defer close(done)
	enc := newUpdateEncoder()
	var arena []byte
	for {
		s.mu.Lock()
		for {
			ready := s.closed || len(s.outbox) > 0 || (s.requested && (s.full || len(s.dirty) > 0 || s.sizeReply != nil || (s.wantCursor && !s.cursorSent)))
			if ready {
				break
			}
			s.cond.Wait()
		}
		if s.closed {
			s.mu.Unlock()
			return
		}
		if len(s.outbox) > 0 {
			out := s.outbox
			s.outbox = nil
			s.mu.Unlock()
			for _, msg := range out {
				if _, err := s.rw.Write(msg); err != nil {
					s.close()
					return
				}
			}
			continue
		}
		var rects []Rect
		if s.full {
			rects = []Rect{{X: 0, Y: 0, W: s.width, H: s.height}}
		} else {
			rects = coalesceRects(s.dirty, s.width, s.height)
		}
		s.dirty = nil
		s.full = false
		s.requested = false
		pf := s.clientPF
		useZlib := s.useZlib
		enc.useZRLE = s.useZRLE
		zlibLevel := s.zlibLevel
		pseudo := appendPseudo(nil, s.takeSizeRectLocked())
		pseudo = appendPseudo(pseudo, s.takeCursorLocked(pf))
		announceQEMU := s.wantQEMU && !s.qemuSent
		s.qemuSent = s.qemuSent || announceQEMU
		var update []rectSnapshot
		update, arena = s.snapshotInto(arena, rects)
		s.mu.Unlock()

		if announceQEMU {
			if _, err := s.rw.Write(qemuKeyEventUpdate()); err != nil {
				s.close()
				return
			}
		}
		payload := enc.encode(update, pf, pseudo, useZlib, zlibLevel)
		if _, err := s.rw.Write(payload); err != nil {
			s.close()
			return
		}
	}
}

type rectSnapshot struct {
	Rect
	Pixels []byte
}

func (s *FramebufferServer) takeCursorLocked(pf PixelFormat) []byte {
	if !s.wantCursor || s.cursorSent {
		return nil
	}
	s.cursorSent = true
	return encodeCursorRect(pf, s.cursor)
}

// snapshotInto copies dirty native framebuffer rows into arena while holding
// the mutex; the slower client-format packing and socket write happen after
// unlock. The write pump owns the arena and reuses it once the update is sent.
func (s *FramebufferServer) snapshotInto(arena []byte, rects []Rect) ([]rectSnapshot, []byte) {
	size := 0
	for i, rc := range rects {
		clipped, ok := clipRect(rc, s.width, s.height)
		if !ok {
			rects[i] = Rect{}
			continue
		}
		rects[i] = clipped
		size += clipped.W * clipped.H * 4
	}
	if cap(arena) < size {
		arena = make([]byte, size)
	}
	arena = arena[:size]
	out := make([]rectSnapshot, 0, len(rects))
	off := 0
	for _, rc := range rects {
		if rc.W == 0 || rc.H == 0 {
			continue
		}
		pixels := arena[off : off+rc.W*rc.H*4]
		off += len(pixels)
		for row := 0; row < rc.H; row++ {
			src := ((rc.Y+row)*s.width + rc.X) * 4
			copy(pixels[row*rc.W*4:(row+1)*rc.W*4], s.fb[src:src+rc.W*4])
		}
		out = append(out, rectSnapshot{Rect: rc, Pixels: pixels})
	}
	return out, arena
}

// qemuKeyEventUpdate is a FramebufferUpdate holding only the pseudo-rectangle
// that tells noVNC the server accepts QEMU extended key events.
func qemuKeyEventUpdate() []byte {
	return appendRectHeader([]byte{0, 0, 0, 1}, Rect{}, pseudoEncodingQEMUKeyEvent)
}

type updateEncoder struct {
	out     []byte
	zlibBuf bytes.Buffer
	zstream zlibStream
	useZRLE bool
	zrle    zrleEncoder
}

func newUpdateEncoder() *updateEncoder {
	e := &updateEncoder{}
	e.zstream.dst = &e.zlibBuf
	return e
}

// encodeUpdate builds a FramebufferUpdate of Raw rectangles.
func encodeUpdate(rects []rectSnapshot, pf PixelFormat, cursor []byte) []byte {
	return newUpdateEncoder().encode(rects, pf, appendPseudo(nil, cursor), false, zlib.BestSpeed)
}

// appendPseudo collects encoded pseudo-rectangles (cursor, desktop size) that
// precede the pixel rectangles of an update.
func appendPseudo(list [][]byte, rect []byte) [][]byte {
	if len(rect) == 0 {
		return list
	}
	return append(list, rect)
}

func (e *updateEncoder) encode(rects []rectSnapshot, pf PixelFormat, pseudo [][]byte, useZlib bool, zlibLevel int) []byte {
	bpp := int(pf.BitsPerPixel) / 8
	if bpp == 0 {
		bpp = 4
	}
	pseudoLen := 0
	for _, p := range pseudo {
		pseudoLen += len(p)
	}
	out := slicesGrow(e.out[:0], updatePayloadSize(rects, bpp, pseudoLen))
	out = append(out, 0, 0) // message-type 0 + padding
	var count [2]byte
	binary.BigEndian.PutUint16(count[:], uint16(len(rects)+len(pseudo)))
	out = append(out, count[:]...)
	for _, p := range pseudo {
		out = append(out, p...)
	}
	for _, rc := range rects {
		if e.useZRLE && isNativePixelFormat(pf) {
			if zrle, err := e.zrle.appendRect(appendRectHeader(out, rc.Rect, encZRLE), rc, zlibLevel); err == nil {
				out = zrle
				continue
			}
		}
		if useZlib && isNativePixelFormat(pf) && len(rc.Pixels) >= 1024 {
			if compressed, ok := e.compress(rc.Pixels, zlibLevel); ok {
				out = appendRectHeader(out, rc.Rect, encZlib)
				var length [4]byte
				binary.BigEndian.PutUint32(length[:], uint32(len(compressed)))
				out = append(out, length[:]...)
				out = append(out, compressed...)
				continue
			}
		}
		out = appendRectHeader(out, rc.Rect, encRaw)
		if isNativePixelFormat(pf) {
			out = append(out, rc.Pixels...)
			continue
		}
		for i := 0; i+3 < len(rc.Pixels); i += 4 {
			out = appendPixel(out, pf, [3]uint8{rc.Pixels[i], rc.Pixels[i+1], rc.Pixels[i+2]}, bpp)
		}
	}
	e.out = out
	return out
}

func slicesGrow(b []byte, n int) []byte {
	if cap(b) < n {
		return make([]byte, 0, n)
	}
	return b
}

func (e *updateEncoder) compress(pixels []byte, level int) ([]byte, bool) {
	e.zlibBuf.Reset()
	if err := e.zstream.writeFlush(pixels, level); err != nil {
		return nil, false
	}
	return e.zlibBuf.Bytes(), true
}

func appendRectHeader(out []byte, rc Rect, encoding int32) []byte {
	var hdr [12]byte
	binary.BigEndian.PutUint16(hdr[0:], uint16(rc.X))
	binary.BigEndian.PutUint16(hdr[2:], uint16(rc.Y))
	binary.BigEndian.PutUint16(hdr[4:], uint16(rc.W))
	binary.BigEndian.PutUint16(hdr[6:], uint16(rc.H))
	binary.BigEndian.PutUint32(hdr[8:], uint32(encoding))
	return append(out, hdr[:]...)
}

func updatePayloadSize(rects []rectSnapshot, bpp, cursorLen int) int {
	size := 4 + cursorLen
	for _, rc := range rects {
		size += 12 + rc.W*rc.H*bpp
	}
	return size
}

func boundingBox(rects []Rect) Rect {
	minX, minY := rects[0].X, rects[0].Y
	maxX, maxY := rects[0].X+rects[0].W, rects[0].Y+rects[0].H
	for _, rc := range rects[1:] {
		minX, minY = min(minX, rc.X), min(minY, rc.Y)
		maxX, maxY = max(maxX, rc.X+rc.W), max(maxY, rc.Y+rc.H)
	}
	return Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

func coalesceRects(rects []Rect, width, height int) []Rect {
	if len(rects) == 0 {
		return nil
	}
	clipped := make([]Rect, 0, len(rects))
	totalArea := 0
	for _, rc := range rects {
		c, ok := clipRect(rc, width, height)
		if !ok {
			continue
		}
		clipped = append(clipped, c)
		totalArea += c.W * c.H
	}
	if len(clipped) == 0 {
		return nil
	}
	if len(clipped) <= 64 && totalArea < (width*height*3)/4 {
		return clipped
	}
	minX, minY := width, height
	maxX, maxY := 0, 0
	for _, rc := range clipped {
		if rc.X < minX {
			minX = rc.X
		}
		if rc.Y < minY {
			minY = rc.Y
		}
		if x2 := rc.X + rc.W; x2 > maxX {
			maxX = x2
		}
		if y2 := rc.Y + rc.H; y2 > maxY {
			maxY = y2
		}
	}
	return []Rect{{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}}
}

func clipRect(rc Rect, width, height int) (Rect, bool) {
	x1, y1 := rc.X, rc.Y
	x2, y2 := rc.X+rc.W, rc.Y+rc.H
	if x1 < 0 {
		x1 = 0
	}
	if y1 < 0 {
		y1 = 0
	}
	if x2 > width {
		x2 = width
	}
	if y2 > height {
		y2 = height
	}
	if x2 <= x1 || y2 <= y1 {
		return Rect{}, false
	}
	return Rect{X: x1, Y: y1, W: x2 - x1, H: y2 - y1}, true
}

func isNativePixelFormat(pf PixelFormat) bool {
	return pf.BitsPerPixel == 32 &&
		pf.Depth == 24 &&
		!pf.BigEndian &&
		pf.TrueColor &&
		pf.RedMax == 255 &&
		pf.GreenMax == 255 &&
		pf.BlueMax == 255 &&
		pf.RedShift == 0 &&
		pf.GreenShift == 8 &&
		pf.BlueShift == 16
}

func appendPixel(out []byte, pf PixelFormat, rgb [3]uint8, bpp int) []byte {
	v := scale(uint32(rgb[0]), pf.RedMax)<<pf.RedShift |
		scale(uint32(rgb[1]), pf.GreenMax)<<pf.GreenShift |
		scale(uint32(rgb[2]), pf.BlueMax)<<pf.BlueShift
	for i := 0; i < bpp; i++ {
		if pf.BigEndian {
			out = append(out, byte(v>>(8*(bpp-1-i))))
		} else {
			out = append(out, byte(v>>(8*i)))
		}
	}
	return out
}

func scale(v8 uint32, maxv uint16) uint32 {
	if maxv == 0 {
		return 0
	}
	return v8 * uint32(maxv) / 255
}

func (s *FramebufferServer) close() {
	s.mu.Lock()
	s.closed = true
	s.cond.Signal()
	s.mu.Unlock()
}

func ignoreEOF(err error) error {
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}
