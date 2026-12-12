package server

import (
	"bytes"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	logBatchBytes    = 64 << 10
	logBatchDelay    = 50 * time.Millisecond
	logPartialIdle   = time.Second
	logMaxLineBytes  = 1 << 20
	logRetainBufSize = 4 * logBatchBytes
)

// lineFrameConn turns a raw log byte stream into text frames that each hold a
// batch of whole, valid UTF-8 lines. A trailing partial line waits for its
// newline (or for idle/close), and an over-long line is truncated rather than
// ending the stream.
type lineFrameConn struct {
	net.Conn

	batchBytes  int
	batchDelay  time.Duration
	partialIdle time.Duration
	maxLine     int

	mu       sync.Mutex
	buf      []byte
	partial  []byte
	dropped  int
	batch    *time.Timer
	idle     *time.Timer
	err      error
	finished bool
}

func newLineFrameConn(conn net.Conn) *lineFrameConn {
	return &lineFrameConn{
		Conn:        conn,
		batchBytes:  logBatchBytes,
		batchDelay:  logBatchDelay,
		partialIdle: logPartialIdle,
		maxLine:     logMaxLineBytes,
	}
}

func (c *lineFrameConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, c.err
	}
	if c.finished {
		return 0, net.ErrClosed
	}
	n := len(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			c.appendPartial(p)
			break
		}
		c.appendPartial(p[:i])
		c.endLine()
		p = p[i+1:]
	}
	if len(c.buf) >= c.batchBytes {
		c.flushLocked()
	} else if len(c.buf) > 0 && c.batch == nil {
		c.batch = time.AfterFunc(c.batchDelay, c.onBatchTimer)
	}
	c.armIdle()
	if c.err != nil {
		return 0, c.err
	}
	return n, nil
}

func (c *lineFrameConn) appendPartial(p []byte) {
	if c.dropped > 0 {
		c.dropped += len(p)
		return
	}
	room := c.maxLine - len(c.partial)
	if len(p) <= room {
		c.partial = append(c.partial, p...)
		return
	}
	c.partial = append(c.partial, p[:room]...)
	c.dropped = len(p) - room
	c.trimSplitRune()
}

// trimSplitRune moves the bytes of a rune cut by the truncation point into the
// dropped count, so the kept prefix stays valid UTF-8.
func (c *lineFrameConn) trimSplitRune() {
	for i := 1; i < utf8.UTFMax && i <= len(c.partial); i++ {
		b := c.partial[len(c.partial)-i]
		if !utf8.RuneStart(b) {
			continue
		}
		if !utf8.FullRune(c.partial[len(c.partial)-i:]) {
			c.dropped += i
			c.partial = c.partial[:len(c.partial)-i]
		}
		return
	}
}

func (c *lineFrameConn) endLine() {
	line := bytes.TrimSuffix(c.partial, []byte{'\r'})
	if utf8.Valid(line) {
		c.buf = append(c.buf, line...)
	} else {
		c.buf = append(c.buf, strings.ToValidUTF8(string(line), "�")...)
	}
	if c.dropped > 0 {
		c.buf = fmt.Appendf(c.buf, " … [truncated %d bytes]", c.dropped)
	}
	c.buf = append(c.buf, '\n')
	c.partial = c.partial[:0]
	c.dropped = 0
}

func (c *lineFrameConn) armIdle() {
	if len(c.partial) == 0 && c.dropped == 0 {
		if c.idle != nil {
			c.idle.Stop()
		}
		return
	}
	if c.idle == nil {
		c.idle = time.AfterFunc(c.partialIdle, c.onIdleTimer)
		return
	}
	c.idle.Reset(c.partialIdle)
}

func (c *lineFrameConn) onBatchTimer() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.batch = nil
	if !c.finished && c.err == nil {
		c.flushLocked()
	}
}

func (c *lineFrameConn) onIdleTimer() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished || c.err != nil || (len(c.partial) == 0 && c.dropped == 0) {
		return
	}
	c.endLine()
	c.flushLocked()
}

func (c *lineFrameConn) flushLocked() {
	if c.batch != nil {
		c.batch.Stop()
		c.batch = nil
	}
	if len(c.buf) == 0 {
		return
	}
	if _, err := c.Conn.Write(c.buf); err != nil {
		c.err = err
	}
	if cap(c.buf) > logRetainBufSize {
		c.buf = nil
	} else {
		c.buf = c.buf[:0]
	}
}

// Flush emits everything buffered, the partial line included, and stops the
// timers. Later writes fail; the underlying connection stays open.
func (c *lineFrameConn) Flush() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.finished {
		return c.err
	}
	c.finished = true
	if c.idle != nil {
		c.idle.Stop()
	}
	if c.err == nil {
		if len(c.partial) > 0 || c.dropped > 0 {
			c.endLine()
		}
		c.flushLocked()
	}
	if c.batch != nil {
		c.batch.Stop()
		c.batch = nil
	}
	return c.err
}

func (c *lineFrameConn) Close() error {
	_ = c.Flush()
	return c.Conn.Close()
}
