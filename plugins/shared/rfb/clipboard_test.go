package rfb

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"net"
	"testing"
	"time"
)

type serverCut struct {
	extended bool
	flags    uint32
	body     []byte
}

func readCutText(t *testing.T, c net.Conn) serverCut {
	t.Helper()
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer func() { _ = c.SetReadDeadline(time.Time{}) }()
	head := make([]byte, 8)
	if _, err := io.ReadFull(c, head); err != nil {
		t.Fatalf("read cut text: %v", err)
	}
	if head[0] != msgServerCutText {
		t.Fatalf("message type %d, want ServerCutText", head[0])
	}
	n := int32(binary.BigEndian.Uint32(head[4:]))
	if n >= 0 {
		body := make([]byte, n)
		if _, err := io.ReadFull(c, body); err != nil {
			t.Fatal(err)
		}
		return serverCut{body: body}
	}
	body := make([]byte, -n)
	if _, err := io.ReadFull(c, body); err != nil {
		t.Fatal(err)
	}
	return serverCut{extended: true, flags: binary.BigEndian.Uint32(body), body: body[4:]}
}

func clientExtended(flags uint32, payload []byte) []byte {
	n := 4 + len(payload)
	b := []byte{msgClientCutText, 0, 0, 0}
	b = binary.BigEndian.AppendUint32(b, uint32(-int32(n)))
	b = binary.BigEndian.AppendUint32(b, flags)
	return append(b, payload...)
}

func clientProvide(t *testing.T, text string) []byte {
	t.Helper()
	raw := append([]byte(text), 0)
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_ = binary.Write(w, binary.BigEndian, uint32(len(raw)))
	_, _ = w.Write(raw)
	_ = w.Close()
	return clientExtended(clipActionProvide|clipFormatText, z.Bytes())
}

func startClipboard(t *testing.T, sink InputSink, encs ...int32) (*FramebufferServer, net.Conn) {
	t.Helper()
	srv, cli := pipe(t)
	s := NewFramebufferServer(srv, 4, 4)
	go func() { _ = s.Serve(sink) }()
	clientHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatalf("read server init: %v", err)
	}
	if _, err := cli.Write(setEncodings(encs...)); err != nil {
		t.Fatal(err)
	}
	return s, cli
}

func send(t *testing.T, c net.Conn, b []byte) {
	t.Helper()
	if _, err := c.Write(b); err != nil {
		t.Fatal(err)
	}
}

func TestExtendedClipboardBringsUnicodeFromTheBrowser(t *testing.T) {
	sink := &recordingSink{}
	_, cli := startClipboard(t, sink, encRaw, pseudoEncodingExtendedClipboard)
	caps := readCutText(t, cli)
	if !caps.extended || caps.flags&clipActionCaps == 0 || caps.flags&clipFormatText == 0 || caps.flags&clipActionProvide == 0 {
		t.Fatalf("caps = %+v, want text with request/notify/provide", caps)
	}
	send(t, cli, clientExtended(clipActionNotify|clipFormatText, nil))
	if req := readCutText(t, cli); req.flags != clipActionRequest|clipFormatText {
		t.Fatalf("after notify got flags %#x, want a text request", req.flags)
	}
	send(t, cli, clientProvide(t, "héllo € 中文 🚀\r\nline two"))
	waitFor(t, func() bool { _, _, clip := sink.snapshot(); return len(clip) == 1 })
	if _, _, clip := sink.snapshot(); clip[0] != "héllo € 中文 🚀\nline two" {
		t.Fatalf("clipboard = %q", clip[0])
	}
}

func TestExtendedClipboardOffersRemoteTextOnRequest(t *testing.T) {
	s, cli := startClipboard(t, &recordingSink{}, encRaw, pseudoEncodingExtendedClipboard)
	readCutText(t, cli)
	s.SetRemoteClipboard("Grüße\nΩ")
	if n := readCutText(t, cli); n.flags != clipActionNotify|clipFormatText {
		t.Fatalf("remote copy announced with %#x, want notify text", n.flags)
	}
	send(t, cli, clientExtended(clipActionRequest|clipFormatText, nil))
	p := readCutText(t, cli)
	if p.flags != clipActionProvide|clipFormatText {
		t.Fatalf("answer flags %#x, want provide text", p.flags)
	}
	zr, err := zlib.NewReader(bytes.NewReader(p.body))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(zr)
	if size := binary.BigEndian.Uint32(raw); int(size) != len(raw)-4 {
		t.Fatalf("size %d, payload %d", size, len(raw)-4)
	}
	if got := string(raw[4:]); got != "Grüße\r\nΩ\x00" {
		t.Fatalf("provided %q, want CRLF and a NUL", got)
	}
}

func TestPlainCutTextForBrowsersWithoutTheExtension(t *testing.T) {
	s, cli := startClipboard(t, &recordingSink{}, encRaw)
	s.SetRemoteClipboard("café €5")
	if got := readCutText(t, cli); got.extended || string(got.body) != "caf\xe9 ?5" {
		t.Fatalf("cut text = %+v, want Latin-1 with ? for €", got)
	}
}

func TestExtendedClipboardRefusesAnInflationBomb(t *testing.T) {
	sink := &recordingSink{}
	_, cli := startClipboard(t, sink, encRaw, pseudoEncodingExtendedClipboard)
	readCutText(t, cli)
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	_ = binary.Write(w, binary.BigEndian, uint32(maxCutText+1))
	_, _ = w.Write(make([]byte, 64<<10))
	_ = w.Close()
	send(t, cli, clientExtended(clipActionProvide|clipFormatText, z.Bytes()))
	send(t, cli, clientProvide(t, "after"))
	waitFor(t, func() bool { _, _, clip := sink.snapshot(); return len(clip) > 0 })
	if _, _, clip := sink.snapshot(); len(clip) != 1 || clip[0] != "after" {
		t.Fatalf("clipboard = %q, want only the well-formed text", clip)
	}
}

func TestExtendedMessagesNeedNegotiation(t *testing.T) {
	sink := &recordingSink{}
	s, cli := startClipboard(t, sink, encRaw)
	send(t, cli, clientProvide(t, "smuggled"))
	s.SetRemoteClipboard("after")
	if got := readCutText(t, cli); got.extended || string(got.body) != "after" {
		t.Fatalf("got %+v, want the plain cut text that follows", got)
	}
	if _, _, clip := sink.snapshot(); len(clip) != 0 {
		t.Fatalf("an unnegotiated provide reached the sink: %q", clip)
	}
}

func TestRemoteTextIsNeverProvidedUnasked(t *testing.T) {
	s, cli := startClipboard(t, &recordingSink{}, encRaw, pseudoEncodingExtendedClipboard)
	readCutText(t, cli)
	// noVNC's caps: text with an unsolicited size of 0.
	send(t, cli, clientExtended(clipActionCaps|clipActionRequest|clipActionNotify|clipActionProvide|clipFormatText, binary.BigEndian.AppendUint32(nil, 0)))
	s.SetRemoteClipboard("0123456789")
	if n := readCutText(t, cli); n.flags != clipActionNotify|clipFormatText {
		t.Fatalf("remote copy sent with %#x, want a notify the client answers with a request", n.flags)
	}
	send(t, cli, clientExtended(clipActionRequest|clipFormatText, nil))
	if p := readCutText(t, cli); p.flags != clipActionProvide|clipFormatText {
		t.Fatalf("answer flags %#x, want provide text", p.flags)
	}
}

func TestViewOnlyDesktopNeverOffersRemoteText(t *testing.T) {
	s, cli := startClipboard(t, nil, encRaw, pseudoEncodingExtendedClipboard)
	s.SetRemoteClipboard("secret")
	_ = cli.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _ := cli.Read(make([]byte, 64)); n != 0 {
		t.Fatalf("a view-only desktop sent %d bytes of clipboard", n)
	}
}

func TestRemoteTextSetBeforeServeIsOfferedOnce(t *testing.T) {
	srv, cli := pipe(t)
	s := NewFramebufferServer(srv, 4, 4)
	s.SetRemoteClipboard("early")
	go func() { _ = s.Serve(&recordingSink{}) }()
	clientHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatal(err)
	}
	if got := readCutText(t, cli); string(got.body) != "early" {
		t.Fatalf("got %+v, want the early copy", got)
	}
}
