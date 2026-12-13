package rfb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf8"
)

// Extended Clipboard (RFB community extension): UTF-8 clipboard text, which
// plain cut text (ISO 8859-1) cannot carry.
const (
	msgServerCutText = 3

	pseudoEncodingExtendedClipboard = -1063131698 // 0xc0a1e5ce

	clipFormatText = 1 << 0

	clipActionCaps    = 1 << 24
	clipActionRequest = 1 << 25
	clipActionPeek    = 1 << 26
	clipActionNotify  = 1 << 27
	clipActionProvide = 1 << 28

	clipActionMask = 0xff000000
	clipFormatMask = 0x0000ffff
)

var errClipboardTooLarge = errors.New("clipboard text exceeds the size limit")

// SetRemoteClipboard offers text copied on the remote desktop to the browser.
// A browser that speaks Extended Clipboard is notified and fetches the UTF-8
// text; any other gets plain cut text with characters outside ISO 8859-1
// replaced by "?". A desktop served without a clipboard sink (view only)
// never offers it.
func (s *FramebufferServer) SetRemoteClipboard(text string) {
	text = truncateUTF8(text, maxCutText)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.served && !s.takesClipboardLocked() {
		return
	}
	s.remoteText = &text
	if s.served {
		s.offerRemoteTextLocked()
	}
}

func (s *FramebufferServer) takesClipboardLocked() bool {
	_, ok := s.sink.(ClipboardSink)
	return ok
}

func (s *FramebufferServer) offerRemoteTextLocked() {
	if !s.takesClipboardLocked() {
		s.remoteText = nil
		return
	}
	if s.extClip {
		s.queueLocked(extendedCutText(clipActionNotify|clipFormatText, nil))
		return
	}
	s.queueLocked(serverCutText(latin1Bytes(*s.remoteText)))
}

// queueLocked hands a message to the write pump, which sends it between
// framebuffer updates without waiting for an update request.
func (s *FramebufferServer) queueLocked(msg []byte) {
	s.outbox = append(s.outbox, msg)
	s.cond.Signal()
}

func (s *FramebufferServer) enableExtendedClipboardLocked() {
	if !s.takesClipboardLocked() || s.extClip {
		return
	}
	s.extClip = true
	caps := make([]byte, 4)
	binary.BigEndian.PutUint32(caps, maxCutText)
	s.queueLocked(extendedCutText(clipActionCaps|clipActionRequest|clipActionPeek|clipActionNotify|clipActionProvide|clipFormatText, caps))
}

// readExtendedCutText handles an Extended Clipboard message of n bytes. One
// from a client that never negotiated the extension is read and dropped.
func (s *FramebufferServer) readExtendedCutText(n int64) error {
	s.mu.Lock()
	negotiated := s.extClip
	s.mu.Unlock()
	if !negotiated || n < 4 || n > maxCutText {
		_, err := io.CopyN(io.Discard, s.rw, n)
		return err
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(s.rw, body); err != nil {
		return err
	}
	flags := binary.BigEndian.Uint32(body)
	if flags&clipActionCaps != 0 {
		// The sizes a client declares bound only unsolicited Provide messages.
		// Remote text is always announced with Notify and provided on request,
		// so they never constrain it.
		return nil
	}
	actions, text := flags&clipActionMask, flags&clipFormatText != 0
	switch actions {
	case clipActionNotify:
		if text {
			s.queue(extendedCutText(clipActionRequest|clipFormatText, nil))
		}
	case clipActionProvide:
		if !text {
			return nil
		}
		got, err := inflateClipboardText(body[4:])
		if err != nil {
			return nil
		}
		if cb, ok := s.sink.(ClipboardSink); ok && got != "" {
			cb.ClientCutText(got)
		}
	case clipActionRequest:
		s.mu.Lock()
		if text && s.remoteText != nil {
			s.queueLocked(provideText(*s.remoteText))
		}
		s.mu.Unlock()
	case clipActionPeek:
		s.mu.Lock()
		formats := uint32(0)
		if s.remoteText != nil {
			formats = clipFormatText
		}
		s.queueLocked(extendedCutText(clipActionNotify|formats, nil))
		s.mu.Unlock()
	}
	return nil
}

func (s *FramebufferServer) queue(msg []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.queueLocked(msg)
}

func serverCutText(text []byte) []byte {
	msg := make([]byte, 8, 8+len(text))
	msg[0] = msgServerCutText
	binary.BigEndian.PutUint32(msg[4:], uint32(len(text)))
	return append(msg, text...)
}

// extendedCutText frames flags and payload as an Extended Clipboard message,
// whose length field is the negated payload size.
func extendedCutText(flags uint32, payload []byte) []byte {
	n := 4 + len(payload)
	msg := make([]byte, 12, 8+n)
	msg[0] = msgServerCutText
	binary.BigEndian.PutUint32(msg[4:], uint32(-int32(n)))
	binary.BigEndian.PutUint32(msg[8:], flags)
	return append(msg, payload...)
}

// provideText packs text as the protocol requires: CRLF line ends, a NUL
// terminator, a big-endian size, all in one zlib stream.
func provideText(text string) []byte {
	raw := []byte(strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n") + "\x00")
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	size := make([]byte, 4)
	binary.BigEndian.PutUint32(size, uint32(len(raw)))
	_, _ = w.Write(size)
	_, _ = w.Write(raw)
	_ = w.Close()
	return extendedCutText(clipActionProvide|clipFormatText, z.Bytes())
}

// inflateClipboardText reads the text entry of a Provide payload, refusing
// any that would inflate past the clipboard limit.
func inflateClipboardText(compressed []byte) (string, error) {
	zr, err := zlib.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return "", err
	}
	defer func() { _ = zr.Close() }()
	size := make([]byte, 4)
	if _, err := io.ReadFull(zr, size); err != nil {
		return "", err
	}
	n := binary.BigEndian.Uint32(size)
	if n > maxCutText {
		return "", errClipboardTooLarge
	}
	raw := make([]byte, n)
	if _, err := io.ReadFull(zr, raw); err != nil {
		return "", err
	}
	text := strings.TrimRight(string(raw), "\x00")
	if !utf8.ValidString(text) {
		text = strings.ToValidUTF8(text, "�")
	}
	return strings.ReplaceAll(text, "\r\n", "\n"), nil
}

func latin1Bytes(text string) []byte {
	out := make([]byte, 0, len(text))
	for _, r := range text {
		if r > 0xff {
			r = '?'
		}
		out = append(out, byte(r))
	}
	return out
}

func truncateUTF8(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
