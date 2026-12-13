package redis

import (
	"bytes"
	"testing"
	"time"
)

// settled ends the settle time, leaving the received-bytes fence alone.
func settled(f *inputFence) { f.settle = time.Time{} }

func TestInputFenceDropsWhatArrivedBeforeIt(t *testing.T) {
	var got bytes.Buffer
	f := &inputFence{w: &got}
	_, _ = f.Write([]byte("abc"))
	f.fence(5)
	settled(f)
	_, _ = f.Write([]byte("de"))
	_, _ = f.Write([]byte("fg"))
	if got.String() != "abcfg" {
		t.Fatalf("forwarded %q", got.String())
	}
}

func TestInputFenceDrainsAPasteOpenAtTheFence(t *testing.T) {
	var got bytes.Buffer
	f := &inputFence{w: &got}
	_, _ = f.Write([]byte("\x1b[2"))
	f.fence(3)
	settled(f)
	before := got.Len()
	_, _ = f.Write([]byte("00~y\r\x1b[20"))
	_, _ = f.Write([]byte("1~n\r"))
	if after := got.String()[before:]; after != "n\r" || f.pastedSinceFence() {
		t.Fatalf("forwarded %q after the fence, pasted %v", after, f.pastedSinceFence())
	}
	f.fence(f.offset + 4)
	settled(f)
	before = got.Len()
	_, _ = f.Write([]byte("\x1b[200~ab"))
	_, _ = f.Write([]byte("c\x1b[201~ok"))
	if after := got.String()[before:]; after != "ok" {
		t.Fatalf("a paste straddling the fence leaked %q", after)
	}
}

func TestInputFenceReportsAPasteAfterIt(t *testing.T) {
	var got bytes.Buffer
	f := &inputFence{w: &got}
	f.fence(0)
	settled(f)
	_, _ = f.Write([]byte("\x1b[200~y\x1b[201~\r"))
	if got.String() != "\x1b[200~y\x1b[201~\r" || !f.pastedSinceFence() {
		t.Fatalf("forwarded %q, pasted %v", got.String(), f.pastedSinceFence())
	}
	f.fence(int64(got.Len()))
	if f.pastedSinceFence() {
		t.Fatal("a new fence starts clean")
	}
}

func TestInputFenceDropsInputArrivingWhileThePromptSettles(t *testing.T) {
	var got bytes.Buffer
	f := &inputFence{w: &got}
	f.fence(0)
	_, _ = f.Write([]byte("y\r\x1b[200~ab"))
	settled(f)
	_, _ = f.Write([]byte("c\x1b[201~n\r"))
	if got.String() != "n\r" {
		t.Fatalf("forwarded %q", got.String())
	}
}

func TestInputFenceCapsPastedLinesLikeTypedOnes(t *testing.T) {
	var got bytes.Buffer
	f := &inputFence{w: &got}
	long := bytes.Repeat([]byte("é"), maxPastedLine)
	_, _ = f.Write([]byte("\x1b[200~"))
	_, _ = f.Write(long)
	_, _ = f.Write([]byte("\rok\x1b[201~tail"))
	want := "\x1b[200~" + string(long[:maxPastedLine]) + "\rok\x1b[201~tail"
	if got.String() != want {
		t.Fatalf("forwarded %d bytes, want %d", got.Len(), len(want))
	}
}
