package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

// Resizer is implemented by channels whose upstream can change terminal size.
type Resizer interface {
	Resize(cols, rows int) error
}

// Terminal control frame types the terminal panel sends in-band. A frame that
// begins with 0x00 carries one of these as JSON instead of keystrokes.
const (
	TerminalControlResize = "resize"
	TerminalControlPause  = "pause"
	TerminalControlResume = "resume"
)

// MaxTerminalDimension caps the columns and rows a client may request.
const MaxTerminalDimension = 1000

type TerminalControl struct {
	Type  string     `json:"type"`
	Cols  int        `json:"cols,omitempty"`
	Rows  int        `json:"rows,omitempty"`
	Theme PanelTheme `json:"theme,omitempty"`
}

// Size returns the requested terminal size clamped to 1..MaxTerminalDimension;
// ok is false when the control is not a resize or the size is not positive.
func (c TerminalControl) Size() (cols, rows int, ok bool) {
	if c.Type != TerminalControlResize || c.Cols <= 0 || c.Rows <= 0 {
		return 0, 0, false
	}
	return min(c.Cols, MaxTerminalDimension), min(c.Rows, MaxTerminalDimension), true
}

func ParseTerminalControl(frame []byte) (TerminalControl, bool) {
	var msg TerminalControl
	if json.Unmarshal(frame, &msg) != nil || msg.Type == "" {
		return TerminalControl{}, false
	}
	return msg, true
}

// ParseResizeControl decodes a terminal control frame's JSON payload (the bytes
// after the 0x00 prefix); ok is false for anything that is not a valid resize.
func ParseResizeControl(frame []byte) (cols, rows int, ok bool) {
	msg, ok := ParseTerminalControl(frame)
	if !ok {
		return 0, 0, false
	}
	return msg.Size()
}

// TerminalBridge is the browser side of an interactive terminal: it splits
// keystrokes from control frames and applies the panel's flow control, pausing
// output while the browser's terminal is still rendering a backlog. A paused
// Output blocks, so the upstream read stalls and backpressure reaches the PTY.
type TerminalBridge struct {
	client ClientStream
	resize func(cols, rows int)
	gate   flowGate
}

// NewTerminalBridge wires client to an upstream; resize may be nil when the
// upstream has no adjustable size.
func NewTerminalBridge(client ClientStream, resize func(cols, rows int)) *TerminalBridge {
	return &TerminalBridge{client: client, resize: resize}
}

// Output is the upstream→browser writer.
func (b *TerminalBridge) Output() io.Writer { return bridgeOutput{b} }

// CopyInput forwards keystrokes to w until the client closes, returning the
// read or write error that ended it.
func (b *TerminalBridge) CopyInput(w io.Writer) error {
	defer b.gate.release()
	buf := make([]byte, 32<<10)
	for {
		n, err := b.client.Read(buf)
		if n > 0 {
			frame := buf[:n]
			if len(frame) > 1 && frame[0] == 0 {
				b.control(frame[1:])
			} else if _, werr := w.Write(frame); werr != nil {
				return werr
			}
		}
		if err != nil {
			return err
		}
	}
}

func (b *TerminalBridge) control(frame []byte) {
	msg, ok := ParseTerminalControl(frame)
	if !ok {
		return
	}
	switch msg.Type {
	case TerminalControlPause:
		b.gate.pause()
	case TerminalControlResume:
		b.gate.release()
	case TerminalControlResize:
		if cols, rows, ok := msg.Size(); ok && b.resize != nil {
			b.resize(cols, rows)
		}
	}
}

type bridgeOutput struct{ b *TerminalBridge }

func (o bridgeOutput) Write(p []byte) (int, error) {
	if err := o.b.gate.wait(o.b.client.Context()); err != nil {
		return 0, err
	}
	return o.b.client.Write(p)
}

type flowGate struct {
	mu      sync.Mutex
	resumed chan struct{}
}

func (g *flowGate) pause() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resumed == nil {
		g.resumed = make(chan struct{})
	}
}

func (g *flowGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.resumed != nil {
		close(g.resumed)
		g.resumed = nil
	}
}

func (g *flowGate) wait(ctx context.Context) error {
	g.mu.Lock()
	resumed := g.resumed
	g.mu.Unlock()
	if resumed == nil {
		return nil
	}
	select {
	case <-resumed:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func channelResizer(ch Channel) func(cols, rows int) {
	r, ok := ch.(Resizer)
	if !ok {
		return nil
	}
	return func(cols, rows int) { _ = r.Resize(cols, rows) }
}

// CopyTerminalInput forwards browser keystrokes from client to ch, applying
// resize control frames to ch when it implements Resizer.
func CopyTerminalInput(ch Channel, client ClientStream) error {
	return NewTerminalBridge(client, channelResizer(ch)).CopyInput(ch)
}

// ServeTerminal bridges an interactive channel to the terminal panel in both
// directions until either side ends. A clean upstream EOF or a client
// disconnect returns nil.
func ServeTerminal(client ClientStream, ch Channel) error {
	bridge := NewTerminalBridge(client, channelResizer(ch))
	errc := make(chan error, 2)
	go func() {
		_, err := io.Copy(bridge.Output(), ch)
		errc <- err
	}()
	go func() { errc <- bridge.CopyInput(ch) }()
	select {
	case <-client.Context().Done():
		return nil
	case err := <-errc:
		if err == nil || errors.Is(err, io.EOF) || client.Context().Err() != nil {
			return nil
		}
		return err
	}
}
