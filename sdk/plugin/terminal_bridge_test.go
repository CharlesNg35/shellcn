package plugin_test

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestTerminalControlSizeClamps(t *testing.T) {
	cases := []struct {
		in         plugin.TerminalControl
		cols, rows int
		ok         bool
	}{
		{plugin.TerminalControl{Type: "resize", Cols: 80, Rows: 24}, 80, 24, true},
		{plugin.TerminalControl{Type: "resize", Cols: 99999, Rows: 5000}, plugin.MaxTerminalDimension, plugin.MaxTerminalDimension, true},
		{plugin.TerminalControl{Type: "resize", Cols: 0, Rows: 24}, 0, 0, false},
		{plugin.TerminalControl{Type: "resize", Cols: -5, Rows: 24}, 0, 0, false},
		{plugin.TerminalControl{Type: "pause"}, 0, 0, false},
	}
	for _, tc := range cases {
		cols, rows, ok := tc.in.Size()
		if cols != tc.cols || rows != tc.rows || ok != tc.ok {
			t.Errorf("%+v.Size() = %d, %d, %v", tc.in, cols, rows, ok)
		}
	}
}

func TestCopyTerminalInputKeepsLoneNUL(t *testing.T) {
	ch := &recordingChannel{}
	client := &scriptedClient{frames: [][]byte{{0}, []byte("a")}}
	if err := plugin.CopyTerminalInput(ch, client); err != io.EOF {
		t.Fatalf("copy: %v", err)
	}
	if got := string(ch.wrote); got != "\x00a" {
		t.Fatalf("keystrokes = %q, want the Ctrl+Space NUL then a", got)
	}
}

type pipeClient struct {
	in     *io.PipeReader
	inW    *io.PipeWriter
	out    chan []byte
	ctx    context.Context
	cancel context.CancelFunc
}

func newPipeClient() *pipeClient {
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	return &pipeClient{in: r, inW: w, out: make(chan []byte, 16), ctx: ctx, cancel: cancel}
}

func (p *pipeClient) Read(b []byte) (int, error) { return p.in.Read(b) }

func (p *pipeClient) Write(b []byte) (int, error) {
	p.out <- append([]byte(nil), b...)
	return len(b), nil
}
func (p *pipeClient) Close() error             { return nil }
func (p *pipeClient) Context() context.Context { return p.ctx }

func (p *pipeClient) send(t *testing.T, s string) {
	t.Helper()
	if _, err := p.inW.Write([]byte(s)); err != nil {
		t.Fatal(err)
	}
}

// keystrokes collects forwarded input; receiving a keystroke proves every
// earlier control frame has been applied.
type keystrokes chan string

func (k keystrokes) Write(p []byte) (int, error) {
	k <- string(p)
	return len(p), nil
}

func (k keystrokes) sync(t *testing.T, client *pipeClient) {
	t.Helper()
	client.send(t, "k")
	if got := <-k; got != "k" {
		t.Fatalf("keystroke = %q", got)
	}
}

func TestTerminalBridgePausesOutputUntilResumed(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	bridge := plugin.NewTerminalBridge(client, nil)
	input := make(keystrokes, 1)
	go func() { _ = bridge.CopyInput(input) }()

	client.send(t, "\x00{\"type\":\"pause\"}")
	input.sync(t, client)
	wrote := make(chan struct{})
	go func() {
		_, _ = bridge.Output().Write([]byte("held"))
		close(wrote)
	}()
	select {
	case <-wrote:
		t.Fatal("output written while paused")
	case <-time.After(50 * time.Millisecond):
	}

	client.send(t, "\x00{\"type\":\"resume\"}")
	select {
	case <-wrote:
	case <-time.After(time.Second):
		t.Fatal("output still blocked after resume")
	}
	if got := string(<-client.out); got != "held" {
		t.Fatalf("output = %q", got)
	}
}

func TestTerminalBridgePausedOutputEndsWithClient(t *testing.T) {
	client := newPipeClient()
	bridge := plugin.NewTerminalBridge(client, nil)
	input := make(keystrokes, 1)
	go func() { _ = bridge.CopyInput(input) }()
	client.send(t, "\x00{\"type\":\"pause\"}")
	input.sync(t, client)
	client.cancel()
	if _, err := bridge.Output().Write([]byte("x")); err == nil {
		t.Fatal("a paused write after disconnect should fail")
	}
}

func TestTerminalBridgeAppliesClampedResize(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	sizes := make(chan [2]int, 1)
	bridge := plugin.NewTerminalBridge(client, func(cols, rows int) { sizes <- [2]int{cols, rows} })
	go func() { _ = bridge.CopyInput(io.Discard) }()
	client.send(t, "\x00{\"type\":\"resize\",\"cols\":0,\"rows\":10}")
	client.send(t, "\x00{\"type\":\"resize\",\"cols\":5000,\"rows\":40}")
	if got := <-sizes; got != [2]int{plugin.MaxTerminalDimension, 40} {
		t.Fatalf("resize = %v", got)
	}
}

type loopChannel struct {
	recordingChannel
	out *strings.Reader
}

func (c *loopChannel) Read(p []byte) (int, error) { return c.out.Read(p) }

func TestServeTerminalReturnsNilOnUpstreamEOF(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	ch := &loopChannel{out: strings.NewReader("prompt$ ")}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeTerminal(client, ch) }()
	if got := string(<-client.out); got != "prompt$ " {
		t.Fatalf("output = %q", got)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ServeTerminal on upstream EOF = %v, want nil", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ServeTerminal did not return on upstream EOF")
	}
}
