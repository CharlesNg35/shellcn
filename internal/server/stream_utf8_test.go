package server

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"unicode/utf8"

	"github.com/coder/websocket"
)

type frameRecorder struct {
	net.Conn
	frames [][]byte
	err    error
}

func (r *frameRecorder) Write(p []byte) (int, error) {
	if r.err != nil {
		return 0, r.err
	}
	r.frames = append(r.frames, append([]byte(nil), p...))
	return len(p), nil
}

func writeChunks(t *testing.T, chunks ...[]byte) *frameRecorder {
	t.Helper()
	rec := &frameRecorder{}
	conn := newUTF8FrameConn(rec)
	for _, chunk := range chunks {
		n, err := conn.Write(chunk)
		if err != nil || n != len(chunk) {
			t.Fatalf("Write(%q) = %d, %v", chunk, n, err)
		}
	}
	for _, frame := range rec.frames {
		if len(frame) == 0 {
			t.Fatal("empty frame written")
		}
		if !utf8.Valid(frame) {
			t.Fatalf("frame %q is not valid UTF-8", frame)
		}
	}
	return rec
}

func joined(rec *frameRecorder) string {
	return string(bytes.Join(rec.frames, nil))
}

func TestUTF8FrameConnCarriesSplitRunes(t *testing.T) {
	text := []byte("aé漢🚀z")
	for first := 0; first <= len(text); first++ {
		for second := first; second <= len(text); second++ {
			rec := writeChunks(t, text[:first], text[first:second], text[second:])
			if got := joined(rec); got != string(text) {
				t.Fatalf("split %d/%d: got %q, want %q", first, second, got, text)
			}
		}
	}
}

func TestUTF8FrameConnByteAtATime(t *testing.T) {
	text := []byte("é😀日")
	chunks := make([][]byte, len(text))
	for i := range text {
		chunks[i] = text[i : i+1]
	}
	rec := writeChunks(t, chunks...)
	if got := joined(rec); got != string(text) {
		t.Fatalf("got %q, want %q", got, text)
	}
	if len(rec.frames) != 3 {
		t.Fatalf("frames = %d, want one per rune", len(rec.frames))
	}
}

func TestUTF8FrameConnLargeChunkBoundary(t *testing.T) {
	text := bytes.Repeat([]byte("é🚀日"), 20000)
	var chunks [][]byte
	for rest := text; len(rest) > 0; {
		n := min(32<<10, len(rest))
		chunks = append(chunks, rest[:n])
		rest = rest[n:]
	}
	if got := joined(writeChunks(t, chunks...)); got != string(text) {
		t.Fatal("32 KiB chunked output was altered")
	}
}

func TestUTF8FrameConnReplacesInvalidBytes(t *testing.T) {
	rec := writeChunks(t, []byte{'a', 0xff, 0xfe, 'b'}, []byte{0xc3, 'x'})
	if got := joined(rec); got != "a�b�x" {
		t.Fatalf("got %q", got)
	}
}

func TestUTF8FrameConnInvalidLeadIsNotCarried(t *testing.T) {
	rec := writeChunks(t, []byte{'a', 0xf8})
	if got := joined(rec); got != "a�" {
		t.Fatalf("got %q", got)
	}
}

func TestUTF8FrameConnReportsWriteError(t *testing.T) {
	boom := errors.New("boom")
	conn := newUTF8FrameConn(&frameRecorder{err: boom})
	if _, err := conn.Write([]byte("x")); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want %v", err, boom)
	}
}

func TestIncompleteRuneSuffix(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"abc", 0},
		{"a\xc3", 1},
		{"a\xf0\x9f", 2},
		{"a\xf0\x9f\x9a", 3},
		{"a\xf0\x9f\x9a\x80", 0},
		{"\x80\x80\x80", 0},
	}
	for _, tc := range cases {
		if got := incompleteRuneSuffix([]byte(tc.in)); got != tc.want {
			t.Errorf("incompleteRuneSuffix(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestUTF8FrameConnFlushesDanglingRuneAsReplacement(t *testing.T) {
	rec := &frameRecorder{}
	conn := newUTF8FrameConn(rec)
	_, _ = conn.Write([]byte("ok \xe6\xbc"))
	flushStreamWire(conn)
	if got := string(bytes.Join(rec.frames, nil)); got != "ok \uFFFD" {
		t.Fatalf("frames = %q, want the cut rune flushed as U+FFFD", got)
	}
	flushStreamWire(conn)
	if n := len(rec.frames); n != 2 {
		t.Fatalf("a second flush wrote again: %d frames", n)
	}
}

func TestStreamWireWrapsOnlyTextStreams(t *testing.T) {
	var opened []websocket.MessageType
	open := func(typ websocket.MessageType) net.Conn {
		opened = append(opened, typ)
		return &frameRecorder{}
	}
	if _, ok := streamWire("binary", open).(*utf8FrameConn); ok {
		t.Fatal("binary (RFB) streams must not be re-framed as UTF-8")
	}
	if _, ok := streamWire("", open).(*utf8FrameConn); !ok {
		t.Fatal("text streams must be kept valid UTF-8")
	}
	if len(opened) != 2 || opened[0] != websocket.MessageBinary || opened[1] != websocket.MessageText {
		t.Fatalf("message types = %v", opened)
	}
}
