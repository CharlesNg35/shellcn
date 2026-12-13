package rfb

import (
	"encoding/binary"
	"io"
	"testing"
)

func TestEncodeCursorRect(t *testing.T) {
	w, h := cursorSize()
	rect := encodeCursorRect(nativePixelFormat(), nil)

	wantLen := 12 + w*h*4 + ((w+7)/8)*h
	if len(rect) != wantLen {
		t.Fatalf("cursor rect len = %d, want %d", len(rect), wantLen)
	}
	if got := int16(binary.BigEndian.Uint16(rect[4:])); int(got) != w {
		t.Errorf("width = %d, want %d", got, w)
	}
	if enc := int32(binary.BigEndian.Uint32(rect[8:])); enc != encCursor {
		t.Errorf("encoding = %d, want %d", enc, encCursor)
	}
}

func TestSetCursorSendsTheShapeWithoutNewPixels(t *testing.T) {
	srv, cli := pipe(t)
	s := NewFramebufferServer(srv, 4, 4)
	go func() { _ = s.Serve(nil) }()
	clientHandshake(t, cli)
	if _, err := io.ReadFull(cli, make([]byte, 24+len("ShellCN"))); err != nil {
		t.Fatalf("read server init: %v", err)
	}
	if _, err := cli.Write(setEncodings(encRaw, encCursor)); err != nil {
		t.Fatal(err)
	}
	requestUpdate(t, cli, false)
	first := readUpdate(t, cli)
	if len(first) != 2 || first[0].enc != encCursor || first[0].W != defaultCursor.W {
		t.Fatalf("first update = %+v, want the default arrow then pixels", first)
	}

	// A 2x1 I-beam half: opaque red with its hotspot on the right pixel, then
	// a transparent pixel.
	s.SetCursor(&Cursor{W: 2, H: 1, HotX: 1, RGBA: []byte{255, 0, 0, 255, 0, 0, 0, 0}})
	requestUpdate(t, cli, true)
	shape := readUpdate(t, cli)
	if len(shape) != 1 || shape[0].enc != encCursor {
		t.Fatalf("update = %+v, want only the cursor", shape)
	}
	if got := shape[0].Rect; got != (Rect{X: 1, Y: 0, W: 2, H: 1}) {
		t.Fatalf("cursor rect = %+v, want hotspot (1,0) and size 2x1", got)
	}
	if mask := shape[0].body[8]; mask != 0x80 {
		t.Fatalf("mask = %08b, want only the first pixel opaque", mask)
	}

	s.SetCursor(&Cursor{})
	requestUpdate(t, cli, true)
	if hidden := readUpdate(t, cli); len(hidden) != 1 || hidden[0].W != 0 || hidden[0].H != 0 {
		t.Fatalf("update = %+v, want an empty cursor that hides the pointer", hidden)
	}
}

func TestSetCursorRefusesShortPixelData(t *testing.T) {
	s := NewFramebufferServer(nil, 4, 4)
	s.SetCursor(&Cursor{W: 4, H: 4, RGBA: make([]byte, 8)})
	if s.cursor != nil {
		t.Fatal("a cursor with too few pixels was accepted")
	}
}
