package rfb

import (
	"encoding/binary"
	"io"
)

const (
	encDesktopSize         = -223
	encExtendedDesktopSize = -308

	// maxDesktopSide bounds a requested desktop dimension; the gateway keeps a
	// full framebuffer copy per stream, so 4096x4096 costs 64 MiB.
	maxDesktopSide = 4096
	minDesktopSide = 200
)

// ExtendedDesktopSize reasons and status codes (RFB community extension).
const (
	resizeReasonServer = 0
	resizeReasonClient = 1

	resizeStatusOK         = 0
	resizeStatusProhibited = 1
	resizeStatusInvalid    = 3
)

// DesktopResizer is an InputSink that can change the remote desktop size when
// the browser asks (noVNC's "match panel size"). RequestResize must not block
// the read loop: the sink answers later with Resize or RejectResize.
type DesktopResizer interface {
	RequestResize(width, height int)
}

type sizeReply struct {
	reason, status int
}

func (s *FramebufferServer) readSetDesktopSize() error {
	head := make([]byte, 7) // padding + width + height + screens + padding
	if _, err := io.ReadFull(s.rw, head); err != nil {
		return err
	}
	if _, err := io.CopyN(io.Discard, s.rw, int64(head[5])*16); err != nil {
		return err
	}
	w := int(binary.BigEndian.Uint16(head[1:]))
	h := int(binary.BigEndian.Uint16(head[3:]))
	resizer, ok := s.sink.(DesktopResizer)
	switch {
	case !ok:
		s.queueSizeReply(sizeReply{resizeReasonClient, resizeStatusProhibited})
	case !validDesktopSize(w, h):
		s.queueSizeReply(sizeReply{resizeReasonClient, resizeStatusInvalid})
	default:
		resizer.RequestResize(w, h)
	}
	return nil
}

func validDesktopSize(w, h int) bool {
	return w >= minDesktopSide && h >= minDesktopSide && w <= maxDesktopSide && h <= maxDesktopSide
}

// Resize switches the framebuffer to width×height and sends the whole new
// picture. requested marks the answer to the browser's SetDesktopSize; false
// announces a change the remote side made on its own.
func (s *FramebufferServer) Resize(width, height int, requested bool) {
	reason := resizeReasonServer
	if requested {
		reason = resizeReasonClient
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if width != s.width || height != s.height {
		s.width, s.height = width, height
		s.fb = make([]byte, width*height*4)
		s.dirty = nil
	}
	s.full = true
	s.queueSizeReplyLocked(sizeReply{reason, resizeStatusOK})
}

// RejectResize answers the browser's SetDesktopSize with a failure, keeping
// the current size.
func (s *FramebufferServer) RejectResize() {
	s.queueSizeReply(sizeReply{resizeReasonClient, resizeStatusInvalid})
}

// Size reports the current framebuffer size.
func (s *FramebufferServer) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.width, s.height
}

func (s *FramebufferServer) queueSizeReply(r sizeReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueSizeReplyLocked(r)
}

func (s *FramebufferServer) queueSizeReplyLocked(r sizeReply) {
	s.sizeReply = &r
	s.cond.Signal()
}

// takeSizeRectLocked returns the pseudo-rectangle announcing the desktop size
// for the next update: a pending reply, or the first announcement that tells
// the browser the desktop can be resized.
func (s *FramebufferServer) takeSizeRectLocked() []byte {
	reply := s.sizeReply
	s.sizeReply = nil
	if reply == nil && s.wantExtSize && !s.extSizeSent {
		if _, ok := s.sink.(DesktopResizer); ok {
			reply = &sizeReply{resizeReasonServer, resizeStatusOK}
		}
	}
	if reply == nil {
		return nil
	}
	if s.wantExtSize {
		s.extSizeSent = true
		return extendedDesktopSizeRect(*reply, s.width, s.height)
	}
	if s.wantDesktopSize && reply.status == resizeStatusOK {
		return appendRectHeader(nil, Rect{W: s.width, H: s.height}, encDesktopSize)
	}
	return nil
}

func extendedDesktopSizeRect(r sizeReply, w, h int) []byte {
	out := appendRectHeader(nil, Rect{X: r.reason, Y: r.status, W: w, H: h}, encExtendedDesktopSize)
	out = append(out, 1, 0, 0, 0) // one screen + padding
	var screen [16]byte
	binary.BigEndian.PutUint16(screen[8:], uint16(w))
	binary.BigEndian.PutUint16(screen[10:], uint16(h))
	return append(out, screen[:]...)
}
