package rdp

import (
	"bytes"
	"encoding/binary"
	"strings"
	"sync"
	"unicode/utf16"
)

// cliprdrChannel is the static virtual channel carrying the RDP clipboard.
const cliprdrChannel = "cliprdr"

// Channel PDU framing (MS-RDPBCGR 2.2.6.1.1).
const (
	channelFlagFirst = 0x01
	channelFlagLast  = 0x02
	channelChunk     = 1600
)

// Clipboard PDUs (MS-RDPECLIP 2.2.1).
const (
	cbMonitorReady       = 0x0001
	cbFormatList         = 0x0002
	cbFormatListResponse = 0x0003
	cbFormatDataRequest  = 0x0004
	cbFormatDataResponse = 0x0005
	cbClipCaps           = 0x0007

	cbResponseOK   = 0x0001
	cbResponseFail = 0x0002

	cbCapsTypeGeneral     = 0x0001
	cbCapsVersion2        = 0x00000002
	cbUseLongFormatNames  = 0x00000002
	cbGeneralCapsLength   = 12
	shortFormatNameLength = 32

	cfText        = 1
	cfUnicodeText = 13
)

// maxClipboardBytes bounds a reassembled clipboard PDU: 1 Mi UTF-16 code
// units, at least the 1 MiB of UTF-8 the browser is given, plus framing.
const maxClipboardBytes = 2<<20 + 64

// cliprdr is the client end of the RDP clipboard for one connection. Remote
// copies are fetched as text and handed to onRemote; local text is announced
// to the server, which asks for it when something on the remote pastes.
type cliprdr struct {
	send     func([]byte)
	onRemote func(string)

	mu         sync.Mutex
	assembly   []byte
	assembling bool
	// cut marks a message longer than maxClipboardBytes: only its start is
	// kept, and a remote copy that long is delivered cut.
	cut       bool
	ready     bool
	longNames bool
	local     *string
	// requested is the format of the one outstanding data request. A newer
	// format list replaces it, so only the latest remote copy is delivered.
	requested uint32
}

func newCliprdr(send func([]byte), onRemote func(string)) *cliprdr {
	return &cliprdr{send: send, onRemote: onRemote}
}

// setLocal makes text the clipboard the remote pastes from.
func (c *cliprdr) setLocal(text string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.local = &text
	if c.ready {
		c.writeLocked(cbFormatList, 0, c.textFormatListLocked())
	}
}

// receive takes one channel PDU, reassembling chunked messages. At most
// maxClipboardBytes of a message are kept.
func (c *cliprdr) receive(pdu []byte) {
	if len(pdu) < 8 {
		return
	}
	flags := binary.LittleEndian.Uint32(pdu[4:])
	data := pdu[8:]
	c.mu.Lock()
	defer c.mu.Unlock()
	if flags&channelFlagFirst != 0 {
		c.assembly, c.assembling, c.cut = c.assembly[:0], true, false
	}
	if !c.assembling {
		return
	}
	if room := maxClipboardBytes - len(c.assembly); len(data) > room {
		data, c.cut = data[:room], true
	}
	c.assembly = append(c.assembly, data...)
	if flags&channelFlagLast == 0 {
		return
	}
	msg, cut := c.assembly, c.cut
	c.assembly, c.assembling, c.cut = nil, false, false
	c.handleLocked(msg, cut)
}

func (c *cliprdr) handleLocked(msg []byte, cut bool) {
	if len(msg) < 8 {
		return
	}
	kind := binary.LittleEndian.Uint16(msg)
	flags := binary.LittleEndian.Uint16(msg[2:])
	size := binary.LittleEndian.Uint32(msg[4:])
	body := msg[8:]
	switch {
	case cut && kind != cbFormatDataResponse:
		return
	case cut:
		// The start of an over-long copy: the browser shows it as too large.
	case uint32(len(body)) < size:
		return
	default:
		body = body[:size]
	}
	switch kind {
	case cbClipCaps:
		c.longNames = serverWantsLongNames(body)
	case cbMonitorReady:
		c.writeLocked(cbClipCaps, 0, generalCaps())
		c.ready = true
		var list []byte
		if c.local != nil {
			list = c.textFormatListLocked()
		}
		c.writeLocked(cbFormatList, 0, list)
	case cbFormatList:
		c.writeLocked(cbFormatListResponse, cbResponseOK, nil)
		formats := parseFormatList(body, c.longNames)
		switch {
		case formats[cfUnicodeText]:
			c.requestLocked(cfUnicodeText)
		case formats[cfText]:
			c.requestLocked(cfText)
		}
	case cbFormatDataResponse:
		format := c.requested
		c.requested = 0
		if flags&cbResponseOK == 0 || format == 0 || c.onRemote == nil {
			return
		}
		text := decodeClipboardText(body, format)
		onRemote := c.onRemote
		c.mu.Unlock()
		onRemote(text)
		c.mu.Lock()
	case cbFormatDataRequest:
		if len(body) < 4 || c.local == nil {
			c.writeLocked(cbFormatDataResponse, cbResponseFail, nil)
			return
		}
		switch binary.LittleEndian.Uint32(body) {
		case cfUnicodeText:
			c.writeLocked(cbFormatDataResponse, cbResponseOK, utf16Text(*c.local))
		case cfText:
			c.writeLocked(cbFormatDataResponse, cbResponseOK, ansiText(*c.local))
		default:
			c.writeLocked(cbFormatDataResponse, cbResponseFail, nil)
		}
	}
}

func (c *cliprdr) requestLocked(format uint32) {
	c.requested = format
	body := make([]byte, 4)
	binary.LittleEndian.PutUint32(body, format)
	c.writeLocked(cbFormatDataRequest, 0, body)
}

func (c *cliprdr) textFormatListLocked() []byte {
	entry := binary.LittleEndian.AppendUint32(nil, cfUnicodeText)
	if c.longNames {
		return append(entry, 0, 0)
	}
	return append(entry, make([]byte, shortFormatNameLength)...)
}

// writeLocked frames a clipboard PDU and sends it in channel-sized chunks.
func (c *cliprdr) writeLocked(kind, flags uint16, body []byte) {
	msg := make([]byte, 8, 8+len(body))
	binary.LittleEndian.PutUint16(msg, kind)
	binary.LittleEndian.PutUint16(msg[2:], flags)
	binary.LittleEndian.PutUint32(msg[4:], uint32(len(body)))
	msg = append(msg, body...)
	for off := 0; off < len(msg); off += channelChunk {
		end := min(off+channelChunk, len(msg))
		var chunkFlags uint32
		if off == 0 {
			chunkFlags |= channelFlagFirst
		}
		if end == len(msg) {
			chunkFlags |= channelFlagLast
		}
		pdu := make([]byte, 8, 8+end-off)
		binary.LittleEndian.PutUint32(pdu, uint32(len(msg)))
		binary.LittleEndian.PutUint32(pdu[4:], chunkFlags)
		c.send(append(pdu, msg[off:end]...))
	}
}

func generalCaps() []byte {
	b := binary.LittleEndian.AppendUint16(nil, 1) // one capability set
	b = binary.LittleEndian.AppendUint16(b, 0)
	b = binary.LittleEndian.AppendUint16(b, cbCapsTypeGeneral)
	b = binary.LittleEndian.AppendUint16(b, cbGeneralCapsLength)
	b = binary.LittleEndian.AppendUint32(b, cbCapsVersion2)
	return binary.LittleEndian.AppendUint32(b, cbUseLongFormatNames)
}

func serverWantsLongNames(body []byte) bool {
	if len(body) < 4 {
		return false
	}
	sets := int(binary.LittleEndian.Uint16(body))
	r := body[4:]
	for range sets {
		if len(r) < 4 {
			return false
		}
		kind := binary.LittleEndian.Uint16(r)
		size := int(binary.LittleEndian.Uint16(r[2:]))
		if size < 4 || size > len(r) {
			return false
		}
		if kind == cbCapsTypeGeneral && size >= cbGeneralCapsLength {
			return binary.LittleEndian.Uint32(r[8:])&cbUseLongFormatNames != 0
		}
		r = r[size:]
	}
	return false
}

// parseFormatList returns the format ids a Format List PDU offers.
func parseFormatList(body []byte, longNames bool) map[uint32]bool {
	formats := map[uint32]bool{}
	for len(body) >= 4 {
		formats[binary.LittleEndian.Uint32(body)] = true
		body = body[4:]
		if !longNames {
			if len(body) < shortFormatNameLength {
				break
			}
			body = body[shortFormatNameLength:]
			continue
		}
		for len(body) >= 2 {
			end := body[0] == 0 && body[1] == 0
			body = body[2:]
			if end {
				break
			}
		}
	}
	return formats
}

func decodeClipboardText(body []byte, format uint32) string {
	var text string
	if format == cfUnicodeText {
		units := make([]uint16, 0, len(body)/2)
		for i := 0; i+1 < len(body); i += 2 {
			u := binary.LittleEndian.Uint16(body[i:])
			if u == 0 {
				break
			}
			units = append(units, u)
		}
		text = string(utf16.Decode(units))
	} else {
		if i := bytes.IndexByte(body, 0); i >= 0 {
			body = body[:i]
		}
		runes := make([]rune, len(body))
		for i, b := range body {
			runes[i] = rune(b)
		}
		text = string(runes)
	}
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func crlf(text string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
}

func utf16Text(text string) []byte {
	units := utf16.Encode([]rune(crlf(text)))
	out := make([]byte, 0, 2*len(units)+2)
	for _, u := range units {
		out = binary.LittleEndian.AppendUint16(out, u)
	}
	return append(out, 0, 0)
}

func ansiText(text string) []byte {
	out := make([]byte, 0, len(text)+1)
	for _, r := range crlf(text) {
		if r > 0xff {
			r = '?'
		}
		out = append(out, byte(r))
	}
	return append(out, 0)
}
