package server

import (
	"bytes"
	"net"
	"sync"
	"unicode/utf8"

	"github.com/coder/websocket"
)

var replacementChar = []byte(string(utf8.RuneError))

// utf8FrameConn keeps every text frame valid UTF-8: browsers fail the whole
// socket on a text frame that does not decode, and upstream reads (PTYs, log
// pipes) split multibyte runes at arbitrary byte offsets. An incomplete trailing
// rune is held back until the next write; genuinely invalid bytes become U+FFFD.
type utf8FrameConn struct {
	net.Conn
	mu    sync.Mutex
	carry []byte
}

func newUTF8FrameConn(conn net.Conn) *utf8FrameConn {
	return &utf8FrameConn{Conn: conn, carry: make([]byte, 0, utf8.UTFMax)}
}

func (c *utf8FrameConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := p
	if len(c.carry) > 0 {
		data = append(append(make([]byte, 0, len(c.carry)+len(p)), c.carry...), p...)
		c.carry = c.carry[:0]
	}
	cut := len(data) - incompleteRuneSuffix(data)
	frame := data[:cut]
	c.carry = append(c.carry, data[cut:]...)
	if len(frame) == 0 {
		return len(p), nil
	}
	if !utf8.Valid(frame) {
		frame = bytes.ToValidUTF8(frame, replacementChar)
	}
	if _, err := c.Conn.Write(frame); err != nil {
		return 0, err
	}
	return len(p), nil
}

// Flush emits a rune the stream ended in the middle of as U+FFFD, which is what
// a decoder would have shown for it, instead of dropping it silently.
func (c *utf8FrameConn) Flush() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.carry) == 0 {
		return nil
	}
	c.carry = c.carry[:0]
	_, err := c.Conn.Write(replacementChar)
	return err
}

// streamWire picks the frame type for a stream socket: noVNC streams raw RFB
// bytes over the negotiated "binary" subprotocol, every other stream rides text
// frames, which must stay valid UTF-8.
func streamWire(subprotocol string, open func(websocket.MessageType) net.Conn) net.Conn {
	if subprotocol == "binary" {
		return open(websocket.MessageBinary)
	}
	return newUTF8FrameConn(open(websocket.MessageText))
}

func flushStreamWire(wire net.Conn) {
	if f, ok := wire.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
}

// incompleteRuneSuffix returns how many trailing bytes start a rune that a later
// write could still complete.
func incompleteRuneSuffix(data []byte) int {
	floor := max(0, len(data)-(utf8.UTFMax-1))
	for i := len(data) - 1; i >= floor; i-- {
		if !utf8.RuneStart(data[i]) {
			continue
		}
		if utf8.FullRune(data[i:]) {
			return 0
		}
		return len(data) - i
	}
	return 0
}
