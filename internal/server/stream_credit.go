package server

import (
	"context"
	"encoding/json"
	"net"
	"sync"
	"time"
)

const (
	// terminalCreditWindow is how much output a terminal client may hold
	// unrendered. Everything past it waits upstream, where an interrupt can
	// still stop it, instead of in socket buffers that only drain at the
	// browser's rendering pace.
	terminalCreditWindow = 256 << 10
	// creditReaderGrace is how long a writer waits for credit while nobody is
	// reading the client's frames: the acks that would grant it are queued
	// behind input the upstream is not taking, so output must flow to unblock it.
	creditReaderGrace = 250 * time.Millisecond
)

// creditConn bounds the output a stream client has received but not yet
// rendered. The client acknowledges with {"type":"ack","bytes":N}, N being the
// bytes of this socket's messages it has processed: UTF-8 bytes on a text
// socket, where every message is valid UTF-8 on both ends, raw bytes on a
// binary one. Until the first ack the conn is unbounded, so a client that never
// acks is served as before.
//
// Acks arrive in-band, so credit returns only while the stream reads its client.
// A stream should keep a Read outstanding, as TerminalBridge does; one that
// reads only between upstream writes leaves the acks queued, and each write past
// the window then waits creditReaderGrace before going out unbounded.
type creditConn struct {
	net.Conn
	ctx    context.Context
	window int64

	mu          sync.Mutex
	wake        chan struct{}
	sent, acked int64
	active      bool
	readers     int
	idleSince   time.Time
}

func newCreditConn(ctx context.Context, conn net.Conn, window int64) *creditConn {
	return &creditConn{Conn: conn, ctx: ctx, window: window, wake: make(chan struct{}), idleSince: time.Now()}
}

func (c *creditConn) Write(p []byte) (int, error) {
	if err := c.waitCredit(); err != nil {
		return 0, err
	}
	n, err := c.Conn.Write(p)
	c.mu.Lock()
	c.sent += int64(n)
	c.mu.Unlock()
	return n, err
}

func (c *creditConn) waitCredit() error {
	for {
		c.mu.Lock()
		if !c.active || c.sent-c.acked < c.window {
			c.mu.Unlock()
			return nil
		}
		wait := creditReaderGrace
		if c.readers == 0 {
			idle := time.Since(c.idleSince)
			if idle >= creditReaderGrace {
				c.mu.Unlock()
				return nil
			}
			wait = creditReaderGrace - idle
		}
		wake := c.wake
		c.mu.Unlock()
		timer := time.NewTimer(wait)
		select {
		case <-wake:
		case <-timer.C:
		case <-c.ctx.Done():
			timer.Stop()
			return c.ctx.Err()
		}
		timer.Stop()
	}
}

// Read hands the client's frames on, consuming its acks.
func (c *creditConn) Read(p []byte) (int, error) {
	for {
		c.mu.Lock()
		c.readers++
		c.mu.Unlock()
		n, err := c.Conn.Read(p)
		c.mu.Lock()
		c.readers--
		if c.readers == 0 {
			c.idleSince = time.Now()
		}
		ack, valid, isAck := parseCreditAck(p[:n])
		if valid {
			c.active = true
			c.acked = max(c.acked, ack)
		}
		c.notifyLocked()
		c.mu.Unlock()
		if !isAck {
			return n, err
		}
		if err != nil {
			return 0, err
		}
	}
}

func (c *creditConn) notifyLocked() {
	close(c.wake)
	c.wake = make(chan struct{})
}

// parseCreditAck reports whether a client frame is an ack, which is consumed
// either way, and whether it carries a usable byte count. A malformed ack never
// activates credit.
func parseCreditAck(frame []byte) (bytes int64, valid, isAck bool) {
	if len(frame) < 2 || frame[0] != 0 || frame[1] != '{' {
		return 0, false, false
	}
	var msg struct {
		Type  string          `json:"type"`
		Bytes json.RawMessage `json:"bytes"`
	}
	if json.Unmarshal(frame[1:], &msg) != nil || msg.Type != "ack" {
		return 0, false, false
	}
	// null decodes into an int64 without error, so it is refused explicitly.
	if string(msg.Bytes) == "null" || json.Unmarshal(msg.Bytes, &bytes) != nil || bytes < 0 {
		return 0, false, true
	}
	return bytes, true, true
}
