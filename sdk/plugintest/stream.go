package plugintest

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// StreamClient drives a WS stream route in-process: Send writes a JSON frame
// to the handler and Next reads the handler's next JSON frame.
type StreamClient struct {
	t      testing.TB
	in     *io.PipeWriter
	frames chan []byte
	outErr error
	cancel context.CancelFunc
	done   chan error
	err    error
}

type pipeStream struct {
	io.Reader
	w   *io.PipeWriter
	ctx context.Context
}

func (p *pipeStream) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeStream) Close() error                { return p.w.Close() }
func (p *pipeStream) Context() context.Context    { return p.ctx }

// OpenStream starts handler on rc and closes it when the test ends.
func OpenStream(t testing.TB, rc *plugin.RequestContext, handler func(*plugin.RequestContext, plugin.ClientStream) error) *StreamClient {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(rc.Ctx)
	c := &StreamClient{t: t, in: inW, frames: make(chan []byte, 1024), cancel: cancel, done: make(chan error, 1)}
	// Reading the handler's frames ahead keeps a handler that writes before it
	// reads (a greeting frame) from deadlocking against Send.
	go func() {
		out := bufio.NewScanner(outR)
		out.Buffer(make([]byte, 0, 64*1024), 64<<20)
		for out.Scan() {
			c.frames <- append([]byte(nil), out.Bytes()...)
		}
		c.outErr = out.Err()
		close(c.frames)
		_, _ = io.Copy(io.Discard, outR)
	}()
	go func() {
		err := handler(rc, &pipeStream{Reader: inR, w: outW, ctx: ctx})
		_ = outW.Close()
		c.done <- err
	}()
	t.Cleanup(c.Close)
	return c
}

func (c *StreamClient) Send(frame any) {
	c.t.Helper()
	raw, err := json.Marshal(frame)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.in.Write(append(raw, '\n')); err != nil {
		c.t.Fatalf("stream send: %v", err)
	}
}

func (c *StreamClient) Next() map[string]any {
	c.t.Helper()
	raw, ok := <-c.frames
	if !ok {
		c.t.Fatalf("stream closed without a frame: %v", c.outErr)
	}
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil {
		c.t.Fatalf("stream frame is not JSON: %v", err)
	}
	return frame
}

// Request sends one frame and returns the reply, skipping interim frames
// marked "progress" and stream "info" frames.
func (c *StreamClient) Request(frame any) map[string]any {
	c.t.Helper()
	c.Send(frame)
	for {
		reply := c.Next()
		if reply["progress"] != true && reply["info"] == nil {
			return reply
		}
	}
}

// Close ends the stream the way a client disconnect does and waits for the
// handler to return. Frames the test has not read by then are discarded, so a
// handler still writing cannot block on a full queue.
func (c *StreamClient) Close() {
	if c.cancel == nil {
		return
	}
	_ = c.in.Close()
	c.cancel()
	c.cancel = nil
	// Frames the test never read must not hold the handler on a full queue.
	go func() {
		for frame := range c.frames {
			_ = frame
		}
	}()
	c.err = <-c.done
}

// Err is what the handler returned, once Close has run.
func (c *StreamClient) Err() error { return c.err }
