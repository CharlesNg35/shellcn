package rdp

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

// clipServer plays the RDP server end of the cliprdr channel.
type clipServer struct {
	t      *testing.T
	sent   [][]byte // reassembled clipboard PDUs the client sent
	chunks [][]byte // raw channel PDUs, for checking the framing
	buf    []byte
	remote []string
	c      *cliprdr
}

func newClipServer(t *testing.T) *clipServer {
	s := &clipServer{t: t}
	s.c = newCliprdr(s.collect, func(text string) { s.remote = append(s.remote, text) })
	return s
}

func (s *clipServer) collect(pdu []byte) {
	s.chunks = append(s.chunks, pdu)
	flags := binary.LittleEndian.Uint32(pdu[4:])
	if flags&channelFlagFirst != 0 {
		s.buf = nil
	}
	s.buf = append(s.buf, pdu[8:]...)
	if flags&channelFlagLast != 0 {
		s.sent = append(s.sent, s.buf)
		s.buf = nil
	}
}

func clipPDU(kind, flags uint16, body []byte) []byte {
	msg := binary.LittleEndian.AppendUint16(nil, kind)
	msg = binary.LittleEndian.AppendUint16(msg, flags)
	msg = binary.LittleEndian.AppendUint32(msg, uint32(len(body)))
	return append(msg, body...)
}

// deliver sends a server PDU to the client in chunks of size bytes.
func (s *clipServer) deliver(msg []byte, size int) {
	for off := 0; off < len(msg); off += size {
		end := min(off+size, len(msg))
		var flags uint32
		if off == 0 {
			flags |= channelFlagFirst
		}
		if end == len(msg) {
			flags |= channelFlagLast
		}
		pdu := binary.LittleEndian.AppendUint32(nil, uint32(len(msg)))
		pdu = binary.LittleEndian.AppendUint32(pdu, flags)
		s.c.receive(append(pdu, msg[off:end]...))
	}
}

func (s *clipServer) take() []uint16 {
	var kinds []uint16
	for _, m := range s.sent {
		kinds = append(kinds, binary.LittleEndian.Uint16(m))
	}
	s.sent = nil
	return kinds
}

func (s *clipServer) last() []byte {
	m := s.sent[len(s.sent)-1]
	return m[8:]
}

func utf16le(text string) []byte {
	var b []byte
	for _, u := range utf16.Encode([]rune(text)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return append(b, 0, 0)
}

func longNameCaps() []byte {
	b := binary.LittleEndian.AppendUint16(nil, 1)
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = binary.LittleEndian.AppendUint16(b, cbCapsTypeGeneral)
	b = binary.LittleEndian.AppendUint16(b, cbGeneralCapsLength)
	b = binary.LittleEndian.AppendUint32(b, cbCapsVersion2)
	return binary.LittleEndian.AppendUint32(b, cbUseLongFormatNames)
}

func ready(s *clipServer, longNames bool) {
	if longNames {
		s.deliver(clipPDU(cbClipCaps, 0, longNameCaps()), channelChunk)
	}
	s.deliver(clipPDU(cbMonitorReady, 0, nil), channelChunk)
}

func equalKinds(a []uint16, b ...uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestClipboardAnswersMonitorReadyWithCapsAndAFormatList(t *testing.T) {
	s := newClipServer(t)
	ready(s, true)
	if kinds := s.take(); !equalKinds(kinds, cbClipCaps, cbFormatList) {
		t.Fatalf("client sent %v, want caps then a format list", kinds)
	}
}

func TestRemoteCopyArrivesAsText(t *testing.T) {
	for _, longNames := range []bool{true, false} {
		s := newClipServer(t)
		ready(s, longNames)
		s.take()
		var list []byte
		if longNames {
			list = binary.LittleEndian.AppendUint32(list, 0xc0a1)
			list = append(list, utf16le("HTML Format")...)
			list = binary.LittleEndian.AppendUint32(list, cfUnicodeText)
			list = append(list, 0, 0)
		} else {
			list = binary.LittleEndian.AppendUint32(list, cfText)
			list = append(list, make([]byte, shortFormatNameLength)...)
			list = binary.LittleEndian.AppendUint32(list, cfUnicodeText)
			list = append(list, make([]byte, shortFormatNameLength)...)
		}
		s.deliver(clipPDU(cbFormatList, 0, list), channelChunk)
		if kinds := s.take(); !equalKinds(kinds[len(kinds)-1:], cbFormatDataRequest) || binary.LittleEndian.Uint32(s.chunkBody(len(s.chunks)-1)) != cfUnicodeText {
			t.Fatalf("longNames=%v: client sent %v, want a request for Unicode text", longNames, kinds)
		}
		text := strings.Repeat("Grüße 中文 🚀\r\n", 200)
		s.deliver(clipPDU(cbFormatDataResponse, cbResponseOK, utf16le(text)), 1000)
		if len(s.remote) != 1 || s.remote[0] != strings.ReplaceAll(text, "\r\n", "\n") {
			t.Fatalf("longNames=%v: remote text = %q", longNames, s.remote)
		}
	}
}

func (s *clipServer) chunkBody(i int) []byte {
	return s.chunks[i][16:]
}

func TestLocalTextIsAnnouncedAndServedInChunks(t *testing.T) {
	s := newClipServer(t)
	ready(s, true)
	s.take()
	text := strings.Repeat("é€ line\n", 300)
	s.c.setLocal(text)
	if kinds := s.take(); !equalKinds(kinds, cbFormatList) {
		t.Fatalf("setLocal sent %v, want a format list", kinds)
	}
	s.chunks = nil
	s.deliver(clipPDU(cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfUnicodeText)), channelChunk)
	if len(s.chunks) < 2 {
		t.Fatalf("response took %d chunks, want it split at %d bytes", len(s.chunks), channelChunk)
	}
	for _, c := range s.chunks {
		if len(c) > 8+channelChunk {
			t.Fatalf("chunk of %d bytes", len(c))
		}
	}
	if got := s.last(); string(got) != string(utf16le(strings.ReplaceAll(text, "\n", "\r\n"))) {
		t.Fatal("Unicode response is not the CRLF text with a NUL")
	}
	s.deliver(clipPDU(cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfText)), channelChunk)
	if got := string(s.last()); !strings.HasPrefix(got, "\xe9? line\r\n") || !strings.HasSuffix(got, "\x00") {
		t.Fatalf("ANSI response starts %q", got[:min(12, len(got))])
	}
}

func TestDataRequestWithoutLocalTextFails(t *testing.T) {
	s := newClipServer(t)
	ready(s, false)
	s.take()
	s.deliver(clipPDU(cbFormatDataRequest, 0, binary.LittleEndian.AppendUint32(nil, cfUnicodeText)), channelChunk)
	m := s.sent[len(s.sent)-1]
	if binary.LittleEndian.Uint16(m) != cbFormatDataResponse || binary.LittleEndian.Uint16(m[2:]) != cbResponseFail {
		t.Fatalf("got %x, want a failed data response", m[:4])
	}
}

func TestOversizedRemoteCopyArrivesCutAndTheChannelKeepsWorking(t *testing.T) {
	s := newClipServer(t)
	ready(s, true)
	s.take()
	list := append(binary.LittleEndian.AppendUint32(nil, cfUnicodeText), 0, 0)
	s.deliver(clipPDU(cbFormatList, 0, list), channelChunk)
	huge := strings.Repeat("x", 3<<20)
	s.deliver(clipPDU(cbFormatDataResponse, cbResponseOK, utf16le(huge)), channelChunk)
	if len(s.remote) != 1 {
		t.Fatalf("%d remote copies, want the cut one", len(s.remote))
	}
	if n := len(s.remote[0]); n < 1<<20 || n >= len(huge) {
		t.Fatalf("cut copy is %d bytes, want at least the 1 MiB the browser shows as too large", n)
	}
	s.deliver(clipPDU(cbFormatList, 0, list), channelChunk)
	s.deliver(clipPDU(cbFormatDataResponse, cbResponseOK, utf16le("still ok")), channelChunk)
	if len(s.remote) != 2 || s.remote[1] != "still ok" {
		t.Fatalf("after an oversized copy the clipboard stopped: %q", s.remote[1:])
	}
}

func TestOversizedNonTextMessagesAreDropped(t *testing.T) {
	s := newClipServer(t)
	ready(s, true)
	s.take()
	s.deliver(clipPDU(cbFormatList, 0, make([]byte, maxClipboardBytes+10)), channelChunk)
	if kinds := s.take(); len(kinds) != 0 {
		t.Fatalf("a cut format list was answered: %v", kinds)
	}
}
