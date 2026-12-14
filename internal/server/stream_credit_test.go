package server

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// messageConn delivers one client message per Read, as websocket.NetConn does,
// and counts the bytes written to the client.
type messageConn struct {
	net.Conn
	in      chan []byte
	written atomic.Int64
}

func newMessageConn() *messageConn { return &messageConn{in: make(chan []byte, 16)} }

func (m *messageConn) Read(p []byte) (int, error) {
	msg, ok := <-m.in
	if !ok {
		return 0, io.EOF
	}
	return copy(p, msg), nil
}

func (m *messageConn) Write(p []byte) (int, error) {
	m.written.Add(int64(len(p)))
	return len(p), nil
}

func ack(n int64) []byte { return fmt.Appendf(nil, "\x00{\"type\":\"ack\",\"bytes\":%d}", n) }

// readLoop reads like a terminal bridge does, forwarding what is not an ack.
func readLoop(c net.Conn) <-chan string {
	got := make(chan string, 16)
	go func() {
		buf := make([]byte, 1024)
		for {
			n, err := c.Read(buf)
			if n > 0 {
				got <- string(buf[:n])
			}
			if err != nil {
				close(got)
				return
			}
		}
	}()
	return got
}

func writeAsync(c net.Conn, p []byte) <-chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.Write(p)
		done <- err
	}()
	return done
}

func TestCreditConnIsUnboundedUntilTheClientAcks(t *testing.T) {
	raw := newMessageConn()
	c := newCreditConn(t.Context(), raw, 8)
	for range 4 {
		if _, err := c.Write([]byte("0123456789")); err != nil {
			t.Fatal(err)
		}
	}
	if got := raw.written.Load(); got != 40 {
		t.Fatalf("written = %d, want 40", got)
	}
}

func TestCreditConnHoldsOutputPastTheWindowUntilAcked(t *testing.T) {
	raw := newMessageConn()
	c := newCreditConn(t.Context(), raw, 16)
	got := readLoop(c)
	raw.in <- ack(0)
	raw.in <- []byte("typed")
	if s := <-got; s != "typed" {
		t.Fatalf("the reader saw %q, want only the keystrokes", s)
	}

	if _, err := c.Write(make([]byte, 16)); err != nil {
		t.Fatal(err)
	}
	blocked := writeAsync(c, make([]byte, 4))
	select {
	case err := <-blocked:
		t.Fatalf("a write past the window went out before any ack (err %v)", err)
	case <-time.After(50 * time.Millisecond):
	}
	raw.in <- ack(16)
	select {
	case err := <-blocked:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the ack did not release the write")
	}
	if got := raw.written.Load(); got != 20 {
		t.Fatalf("written = %d, want 20", got)
	}
}

func TestCreditConnLetsOutputThroughWhenNobodyReadsTheAcks(t *testing.T) {
	raw := newMessageConn()
	c := newCreditConn(t.Context(), raw, 4)
	raw.in <- ack(0)
	buf := make([]byte, 64)
	raw.in <- []byte("x")
	if _, err := c.Read(buf); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := c.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(started); waited > 2*creditReaderGrace {
		t.Fatalf("waited %v for credit with no reader", waited)
	}
}

func TestCreditConnWriteEndsWithTheStream(t *testing.T) {
	raw := newMessageConn()
	ctx, cancel := context.WithCancel(t.Context())
	c := newCreditConn(ctx, raw, 4)
	readLoop(c)
	raw.in <- ack(0)
	time.Sleep(20 * time.Millisecond)
	if _, err := c.Write(make([]byte, 4)); err != nil {
		t.Fatal(err)
	}
	blocked := writeAsync(c, []byte("z"))
	cancel()
	select {
	case err := <-blocked:
		if err == nil {
			t.Fatal("a write cut off by the stream's end reported success")
		}
	case <-time.After(time.Second):
		t.Fatal("the write stayed blocked after the stream ended")
	}
}

func TestParseCreditAckOnlyTakesAckControlFrames(t *testing.T) {
	cases := []struct {
		frame        string
		bytes        int64
		valid, isAck bool
	}{
		{"\x00{\"type\":\"ack\",\"bytes\":42}", 42, true, true},
		{"\x00{\"bytes\":42,\"type\":\"ack\"}", 42, true, true},
		{"\x00{ \"type\" : \"ack\", \"bytes\": 0 }", 0, true, true},
		{"\x00{\"type\":\"ack\",\"bytes\":-1}", 0, false, true},
		{"\x00{\"type\":\"ack\"}", 0, false, true},
		{"\x00{\"type\":\"ack\",\"bytes\":null}", 0, false, true},
		{"\x00{\"type\":\"ack\",\"bytes\":\"42\"}", 0, false, true},
		{"\x00{\"type\":\"ack\",\"bytes\":1.5}", 0, false, true},
		{"\x00{\"type\":\"resize\",\"cols\":80}", 0, false, false},
		{"\x00{\"type\":\"ack\",", 0, false, false},
		{"{\"type\":\"ack\",\"bytes\":42}", 0, false, false},
		{"\x00", 0, false, false},
		{"ls\r", 0, false, false},
	}
	for _, tc := range cases {
		got, valid, isAck := parseCreditAck([]byte(tc.frame))
		if got != tc.bytes || valid != tc.valid || isAck != tc.isAck {
			t.Errorf("parseCreditAck(%q) = %d, %v, %v; want %d, %v, %v", tc.frame, got, valid, isAck, tc.bytes, tc.valid, tc.isAck)
		}
	}
}

func TestMalformedAckNeitherActivatesCreditNorReachesTheReader(t *testing.T) {
	raw := newMessageConn()
	c := newCreditConn(t.Context(), raw, 16)
	got := readLoop(c)
	raw.in <- []byte("\x00{\"type\":\"ack\",\"bytes\":-5}")
	raw.in <- []byte("\x00{\"type\":\"ack\"}")
	raw.in <- []byte("typed")
	if s := <-got; s != "typed" {
		t.Fatalf("the reader saw %q, want only the keystrokes", s)
	}
	for range 4 {
		select {
		case err := <-writeAsync(c, make([]byte, 16)):
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(time.Second):
			t.Fatal("a malformed ack activated credit and held output")
		}
	}
}
