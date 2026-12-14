package grpcplugin

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"time"

	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// chunkStream is the common surface of the Conn.Pipe client and server streams.
type chunkStream interface {
	Send(*pluginv1.Chunk) error
	Recv() (*pluginv1.Chunk, error)
}

// streamConn presents a Conn.Pipe byte stream as a net.Conn. Deadlines are
// no-ops: the stream's lifetime is governed by its context and Close.
type streamConn struct {
	stream    chunkStream
	onClose   func()
	closeOnce sync.Once

	rmu      sync.Mutex
	readOnce sync.Once
	readCh   chan readResult
	buf      []byte
	readErr  error

	deadlineMu sync.Mutex
	readUntil  time.Time
	writeUntil time.Time
	readWake   chan struct{}
	wmu        sync.Mutex
	wclosed    bool
}

func newStreamConn(stream chunkStream, onClose func()) *streamConn {
	return &streamConn{stream: stream, onClose: onClose, readCh: make(chan readResult, 1), readWake: make(chan struct{})}
}

func (c *streamConn) Read(p []byte) (int, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	if err := c.fill(); err != nil {
		return 0, err
	}
	n := copy(p, c.buf)
	c.buf = c.buf[n:]
	return n, nil
}

// WriteTo hands each chunk the peer sent to w in a single Write, so streams
// whose framing is one-message-per-write (canvas frames, NDJSON panels) keep
// their boundaries across a Bridge instead of being re-cut by io.Copy's buffer.
func (c *streamConn) WriteTo(w io.Writer) (int64, error) {
	c.rmu.Lock()
	defer c.rmu.Unlock()
	var total int64
	for {
		if err := c.fill(); err != nil {
			if errors.Is(err, io.EOF) {
				return total, nil
			}
			return total, err
		}
		n, err := w.Write(c.buf)
		c.buf = c.buf[n:]
		total += int64(n)
		if err != nil {
			return total, err
		}
		if len(c.buf) > 0 {
			return total, io.ErrShortWrite
		}
	}
}

// fill blocks until buf holds unread bytes, honouring the read deadline.
func (c *streamConn) fill() error {
	if len(c.buf) > 0 {
		return nil
	}
	if c.readErr != nil {
		return c.readErr
	}
	c.readOnce.Do(func() {
		plugin.Go("plugin stream receive", func() {
			if err := plugin.Safely("plugin stream receive", func() error { c.recvLoop(); return nil }); err != nil {
				c.readCh <- readResult{err: err}
			}
		})
	})
	for len(c.buf) == 0 {
		deadline, wake := c.readDeadline()
		if timeout := deadlineTimeout(deadline); timeout <= 0 && !deadline.IsZero() {
			return timeoutError{}
		} else if deadline.IsZero() {
			select {
			case got := <-c.readCh:
				if got.err != nil {
					c.readErr = got.err
					return got.err
				}
				c.buf = got.data
			case <-wake:
				continue
			}
		} else {
			timer := time.NewTimer(timeout)
			select {
			case got := <-c.readCh:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				if got.err != nil {
					c.readErr = got.err
					return got.err
				}
				c.buf = got.data
			case <-timer.C:
				return timeoutError{}
			case <-wake:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				continue
			}
		}
	}
	return nil
}

func (c *streamConn) Write(p []byte) (int, error) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if c.wclosed {
		return 0, net.ErrClosed
	}
	if deadline, ok := c.writeDeadline(); ok && !deadline.After(time.Now()) {
		return 0, timeoutError{}
	}
	if err := c.stream.Send(&pluginv1.Chunk{Data: append([]byte(nil), p...)}); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *streamConn) Close() error {
	c.closeOnce.Do(func() {
		// gRPC forbids CloseSend concurrently with Send. A Write blocked in Send
		// is released by onClose cancelling the stream instead.
		if c.wmu.TryLock() {
			c.wclosed = true
			if cs, ok := c.stream.(interface{ CloseSend() error }); ok {
				_ = cs.CloseSend()
			}
			c.wmu.Unlock()
		}
		if c.onClose != nil {
			c.onClose()
		}
	})
	return nil
}

func (*streamConn) LocalAddr() net.Addr  { return pipeAddr{} }
func (*streamConn) RemoteAddr() net.Addr { return pipeAddr{} }
func (c *streamConn) SetDeadline(t time.Time) error {
	c.setReadDeadline(t)
	c.setWriteDeadline(t)
	return nil
}

func (c *streamConn) SetReadDeadline(t time.Time) error {
	c.setReadDeadline(t)
	return nil
}

func (c *streamConn) SetWriteDeadline(t time.Time) error {
	c.setWriteDeadline(t)
	return nil
}

type readResult struct {
	data []byte
	err  error
}

type timeoutError struct{}

func (timeoutError) Error() string   { return "i/o timeout" }
func (timeoutError) Timeout() bool   { return true }
func (timeoutError) Temporary() bool { return true }

func (c *streamConn) recvLoop() {
	for {
		chunk, err := c.stream.Recv()
		if err != nil {
			c.readCh <- readResult{err: err}
			return
		}
		c.readCh <- readResult{data: chunk.GetData()}
	}
}

func (c *streamConn) readDeadline() (time.Time, <-chan struct{}) {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.readUntil, c.readWake
}

func (c *streamConn) writeDeadline() (time.Time, bool) {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	return c.writeUntil, !c.writeUntil.IsZero()
}

func (c *streamConn) setReadDeadline(t time.Time) {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	c.readUntil = t
	close(c.readWake)
	c.readWake = make(chan struct{})
}

func (c *streamConn) setWriteDeadline(t time.Time) {
	c.deadlineMu.Lock()
	defer c.deadlineMu.Unlock()
	c.writeUntil = t
}

func deadlineTimeout(deadline time.Time) time.Duration {
	if deadline.IsZero() {
		return 0
	}
	return time.Until(deadline)
}

type pipeAddr struct{}

func (pipeAddr) Network() string { return "shellcn-broker" }
func (pipeAddr) String() string  { return "broker" }

// pipeServer adapts a per-conn handler to the Conn service: handle runs once per
// brokered Pipe with the stream presented as a net.Conn and the stream context.
type pipeServer struct {
	pluginv1.UnimplementedConnServer
	handle func(ctx context.Context, conn net.Conn) error
}

// NewPipeServer serves handle over a brokered Conn.Pipe (one call per conn).
func NewPipeServer(handle func(ctx context.Context, conn net.Conn) error) pluginv1.ConnServer {
	return &pipeServer{handle: handle}
}

// Pipe ends the stream with the handler's error, typed through the error map,
// so the peer can tell the user why a stream that had opened stopped.
func (p *pipeServer) Pipe(stream pluginv1.Conn_PipeServer) error {
	return StatusFromError(p.handle(stream.Context(), newStreamConn(stream, nil)))
}

// NewConnBridge serves a real conn over a brokered Conn.Pipe stream.
func NewConnBridge(target net.Conn) pluginv1.ConnServer {
	return NewPipeServer(func(_ context.Context, conn net.Conn) error {
		Bridge(target, conn)
		return nil
	})
}

// DialConn dials a brokered Conn served under id and presents it as a net.Conn.
func DialConn(broker *goplugin.GRPCBroker, id uint32) (net.Conn, error) {
	cc, err := broker.Dial(id)
	if err != nil {
		return nil, err
	}
	streamCtx, cancel := context.WithCancel(context.Background())
	stream, err := pluginv1.NewConnClient(cc).Pipe(streamCtx)
	if err != nil {
		cancel()
		_ = cc.Close()
		return nil, err
	}
	return newStreamConn(stream, func() { cancel(); _ = cc.Close() }), nil
}

// Relay copies both ways between local and a brokered peer conn until either
// side ends, and returns the error the peer's handler ended the stream with,
// decoded (nil when the peer ended cleanly or local ended first). Unlike
// Bridge it leaves local open, so its owner can close it with that reason; the
// copy reading local ends when the owner closes it.
func Relay(local io.ReadWriter, peer net.Conn) error {
	var peerErr error
	peerDone := make(chan struct{})
	localDone := make(chan struct{})
	plugin.Go("plugin relay from peer", func() {
		defer close(peerDone)
		peerErr = plugin.Safely("plugin relay from peer", func() error {
			_, err := io.Copy(local, peer)
			return err
		})
	})
	plugin.Go("plugin relay to peer", func() {
		defer close(localDone)
		_, _ = io.Copy(peer, local)
	})
	select {
	case <-peerDone:
		_ = peer.Close()
		if errors.Is(peerErr, plugin.ErrPanicked) {
			return peerErr
		}
		if st, ok := status.FromError(peerErr); !ok || peerErr == nil || st.Code() == codes.Canceled {
			return nil
		}
		return ErrorFromStatus(peerErr)
	case <-localDone:
		_ = peer.Close()
		<-peerDone
		return nil
	}
}

// Bridge copies bytes both ways between two conns until either side ends, then
// closes both (closes are idempotent for brokered conns).
func Bridge(a, b io.ReadWriteCloser) {
	done := make(chan struct{}, 2)
	cp := func(dst io.Writer, src io.Reader) func() {
		return func() {
			defer func() { done <- struct{}{} }()
			_, _ = io.Copy(dst, src)
		}
	}
	plugin.Go("plugin bridge", cp(a, b))
	plugin.Go("plugin bridge", cp(b, a))
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}
