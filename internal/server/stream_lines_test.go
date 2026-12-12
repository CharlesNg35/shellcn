package server

import (
	"errors"
	"net"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

type frameRecorder struct {
	net.Conn
	mu     sync.Mutex
	frames []string
	err    error
	block  chan struct{}
	closed bool
}

func (r *frameRecorder) Write(p []byte) (int, error) {
	if r.block != nil {
		<-r.block
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.err != nil {
		return 0, r.err
	}
	r.frames = append(r.frames, string(p))
	return len(p), nil
}

func (r *frameRecorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	return nil
}

func (r *frameRecorder) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.frames...)
}

func testLineConn(rec *frameRecorder) *lineFrameConn {
	c := newLineFrameConn(rec)
	c.batchDelay = time.Hour
	c.partialIdle = time.Hour
	return c
}

func assertWholeLineFrames(t *testing.T, frames []string) {
	t.Helper()
	for _, f := range frames {
		if !strings.HasSuffix(f, "\n") {
			t.Fatalf("frame %q does not end on a line boundary", f)
		}
		if !utf8.ValidString(f) {
			t.Fatalf("frame %q is not valid UTF-8", f)
		}
	}
}

func TestLineFrameConnCarriesPartialLinesAndSplitRunes(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	word := "héllo ✓ wörld\n"
	b := []byte(word + word)
	for i := range b {
		if _, err := c.Write(b[i : i+1]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Write([]byte("tail without newline")); err != nil {
		t.Fatal(err)
	}
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	frames := rec.snapshot()
	assertWholeLineFrames(t, frames)
	if got, want := strings.Join(frames, ""), word+word+"tail without newline\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestLineFrameConnBatchesSmallWritesIntoFewFrames(t *testing.T) {
	rec := &frameRecorder{}
	c := newLineFrameConn(rec)
	c.batchDelay = 20 * time.Millisecond
	for i := range 5000 {
		if _, err := c.Write([]byte("line " + strings.Repeat("x", i%7) + "\n")); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(80 * time.Millisecond)
	frames := rec.snapshot()
	assertWholeLineFrames(t, frames)
	if len(frames) == 0 || len(frames) > 3 {
		t.Fatalf("5000 small lines became %d frames, want 1..3", len(frames))
	}
	if got := strings.Count(strings.Join(frames, ""), "\n"); got != 5000 {
		t.Fatalf("lines = %d, want 5000", got)
	}
	_ = c.Flush()
}

func TestLineFrameConnFlushesAtBatchThreshold(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	line := strings.Repeat("a", 1023) + "\n"
	for range 64 {
		if _, err := c.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	frames := rec.snapshot()
	if len(frames) != 1 || len(frames[0]) != 64*1024 {
		t.Fatalf("frames = %d (first %d bytes), want one 64 KiB frame", len(frames), len(firstOr(frames)))
	}
}

func firstOr(frames []string) string {
	if len(frames) == 0 {
		return ""
	}
	return frames[0]
}

func TestLineFrameConnFlushesPartialLineWhenIdle(t *testing.T) {
	rec := &frameRecorder{}
	c := newLineFrameConn(rec)
	c.partialIdle = 30 * time.Millisecond
	if _, err := c.Write([]byte("Password: ")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for len(rec.snapshot()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := rec.snapshot(); len(got) != 1 || got[0] != "Password: \n" {
		t.Fatalf("frames = %q", got)
	}
	_ = c.Flush()
}

func TestLineFrameConnTruncatesOverlongLineAndContinues(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	c.maxLine = 10
	if _, err := c.Write([]byte("0123456789ABCDEF")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("GHIJ\nnext line\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	want := "0123456789 … [truncated 10 bytes]\nnext line\n"
	if got := strings.Join(rec.snapshot(), ""); got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestLineFrameConnTruncationKeepsRunesWhole(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	c.maxLine = 4
	if _, err := c.Write([]byte("ab✓cd\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	frames := rec.snapshot()
	assertWholeLineFrames(t, frames)
	if got, want := strings.Join(frames, ""), "ab … [truncated 5 bytes]\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestLineFrameConnReplacesInvalidUTF8AndCRLF(t *testing.T) {
	rec := &frameRecorder{}
	c := testLineConn(rec)
	if _, err := c.Write([]byte("bad \xff\xfe byte\r\nok\n")); err != nil {
		t.Fatal(err)
	}
	_ = c.Flush()
	if got, want := strings.Join(rec.snapshot(), ""), "bad � byte\nok\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestLineFrameConnReportsWriteErrorOnNextWrite(t *testing.T) {
	boom := errors.New("socket gone")
	rec := &frameRecorder{err: boom}
	c := newLineFrameConn(rec)
	c.batchDelay = 5 * time.Millisecond
	if _, err := c.Write([]byte("one\n")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for {
		_, err := c.Write([]byte("two\n"))
		if errors.Is(err, boom) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("write error was never reported, last err %v", err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := c.Flush(); !errors.Is(err, boom) {
		t.Fatalf("Flush = %v, want %v", err, boom)
	}
}

func TestLineFrameConnBackpressureBlocksWriter(t *testing.T) {
	rec := &frameRecorder{block: make(chan struct{})}
	c := testLineConn(rec)
	c.batchBytes = 4
	done := make(chan struct{})
	go func() {
		_, _ = c.Write([]byte("hello\n"))
		_, _ = c.Write([]byte("world\n"))
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("writes completed while the socket was blocked")
	case <-time.After(50 * time.Millisecond):
	}
	close(rec.block)
	<-done
	_ = c.Flush()
}

func TestLineFrameConnCloseFlushesAndStopsTimers(t *testing.T) {
	before := runtime.NumGoroutine()
	for range 50 {
		rec := &frameRecorder{}
		c := newLineFrameConn(rec)
		_, _ = c.Write([]byte("whole\npartial"))
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(rec.snapshot(), ""); got != "whole\npartial\n" {
			t.Fatalf("output = %q", got)
		}
		if !rec.closed {
			t.Fatal("underlying conn not closed")
		}
		if _, err := c.Write([]byte("late\n")); err == nil {
			t.Fatal("write after close succeeded")
		}
	}
	time.Sleep(1200 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+2 {
		t.Fatalf("goroutines %d -> %d after closing framers", before, after)
	}
}
