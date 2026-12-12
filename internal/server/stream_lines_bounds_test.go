package server

import (
	"strings"
	"testing"
	"time"
)

func TestLineFrameConnSplitsOneLargeWriteIntoBoundedFrames(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	line := strings.Repeat("a", 1023) + "\n"
	if _, err := c.Write([]byte(strings.Repeat(line, 300))); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	frames := rec.snapshot()
	assertWholeLineFrames(t, frames)
	if len(frames) < 4 {
		t.Fatalf("frames = %d, want the 300 KiB write split into several", len(frames))
	}
	for _, f := range frames {
		if len(f) > c.batchBytes+len(line) {
			t.Fatalf("frame of %d bytes exceeds the batch bound", len(f))
		}
	}
}

func TestLineFrameConnFlushesAGrowingPartialLineByAge(t *testing.T) {
	rec := &frameRecorder{}
	c := newLineFrameConn(rec)
	c.partialIdle = 100 * time.Millisecond
	c.partialMaxAge = 150 * time.Millisecond
	for i := range 20 {
		if _, err := c.Write([]byte("\r" + strings.Repeat("#", i))); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	got := rec.snapshot()
	_ = c.Flush()
	if len(got) == 0 {
		t.Fatal("a partial line growing faster than the idle delay was never flushed")
	}
	assertWholeLineFrames(t, got)
}

func TestLineFrameConnIdleFlushKeepsASplitRuneWhole(t *testing.T) {
	rec := &frameRecorder{}
	c := newLineFrameConn(rec)
	c.partialIdle = 30 * time.Millisecond
	if _, err := c.Write([]byte("caf\xc3")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(rec.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if _, err := c.Write([]byte("\xa9\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	if got, want := strings.Join(rec.snapshot(), ""), "caf\né\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestLineFrameConnKeepsTheLastCarriageReturnSegment(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	if _, err := c.Write([]byte("\r10%\r50%\r100% done\r\nnext\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	if got, want := strings.Join(rec.snapshot(), ""), "100% done\nnext\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}
