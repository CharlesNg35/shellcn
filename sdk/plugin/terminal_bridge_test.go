package plugin_test

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync/atomic"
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

func TestTerminalBridgeKeepsLoneNUL(t *testing.T) {
	ch := &recordingChannel{}
	client := &scriptedClient{frames: [][]byte{{0}, []byte("a")}}
	if err := plugin.NewTerminalBridge(client, resizeOf(ch)).CopyInput(ch); !errors.Is(err, io.EOF) {
		t.Fatalf("copy: %v", err)
	}
	if got := string(ch.wrote); got != "\x00a" {
		t.Fatalf("keystrokes = %q, want the Ctrl+Space NUL then a", got)
	}
}

type pipeClient struct {
	in      *io.PipeReader
	inW     *io.PipeWriter
	out     chan []byte
	discard bool
	ctx     context.Context
	cancel  context.CancelFunc
}

func newPipeClient() *pipeClient {
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	return &pipeClient{in: r, inW: w, out: make(chan []byte, 16), ctx: ctx, cancel: cancel}
}

func (p *pipeClient) Read(b []byte) (int, error) { return p.in.Read(b) }

func (p *pipeClient) Write(b []byte) (int, error) {
	if p.discard {
		return len(b), nil
	}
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

// sendAll writes frames without a test handle, for use from a goroutine when
// the bridge may stop reading.
func (p *pipeClient) sendAll(frames ...string) {
	for _, f := range frames {
		if _, err := p.inW.Write([]byte(f)); err != nil {
			return
		}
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

// Input ending releases a pause, which raced the paused write above; the write
// must fail on the gone client either way.
func TestTerminalBridgeOutputFailsOnceTheClientIsGone(t *testing.T) {
	client := newPipeClient()
	bridge := plugin.NewTerminalBridge(client, nil)
	input := make(keystrokes, 1)
	copied := make(chan struct{})
	go func() {
		_ = bridge.CopyInput(input)
		close(copied)
	}()
	client.send(t, "\x00{\"type\":\"pause\"}")
	input.sync(t, client)
	client.cancel()
	<-copied
	if _, err := bridge.Output().Write([]byte("x")); err == nil {
		t.Fatal("a write after the client is gone should fail")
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

// halfCloseChannel answers only once its write side is closed, like a shell
// that prints a farewell after its input ends.
type halfCloseChannel struct {
	recordingChannel
	out  *io.PipeReader
	outW *io.PipeWriter
}

func (c *halfCloseChannel) Read(p []byte) (int, error) { return c.out.Read(p) }

func (c *halfCloseChannel) CloseWrite() error {
	go func() {
		_, _ = c.outW.Write([]byte("logout\r\n"))
		_ = c.outW.Close()
	}()
	return nil
}

func TestServeTerminalDrainsOutputAfterInputEnds(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	r, w := io.Pipe()
	ch := &halfCloseChannel{out: r, outW: w}
	done := make(chan error, 1)
	go func() { done <- plugin.ServeTerminal(client, ch) }()
	client.send(t, "exit\r")
	_ = client.inW.Close()
	select {
	case got := <-client.out:
		if string(got) != "logout\r\n" {
			t.Fatalf("output after input EOF = %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("upstream output after input EOF was dropped")
	}
	if err := <-done; err != nil {
		t.Fatalf("ServeTerminal = %v, want nil", err)
	}
	if string(ch.wrote) != "exit\r" {
		t.Fatalf("keystrokes = %q", ch.wrote)
	}
}

// echoUpstream behaves like a line editor: every keystroke it accepts is echoed
// through the bridge's output, so it blocks while output is paused.
type echoUpstream struct {
	out  io.Writer
	seen chan string
}

func (e echoUpstream) Write(p []byte) (int, error) {
	if _, err := e.out.Write(p); err != nil {
		return 0, err
	}
	e.seen <- string(p)
	return len(p), nil
}

func TestTerminalBridgeReadsControlsWhileUpstreamBlocks(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	bridge := plugin.NewTerminalBridge(client, nil)
	upstream := echoUpstream{out: bridge.Output(), seen: make(chan string, 4)}
	go func() { _ = bridge.CopyInput(upstream) }()

	go client.sendAll("\x00{\"type\":\"pause\"}", "a", "b", "\x00{\"type\":\"resume\"}")
	for _, want := range []string{"a", "b"} {
		select {
		case got := <-upstream.seen:
			if got != want {
				t.Fatalf("keystroke = %q, want %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("resume was never read while the upstream was blocked on %q", want)
		}
	}
}

func TestTerminalBridgeResizeDoesNotBlockInput(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	unblock := make(chan struct{})
	defer close(unblock)
	bridge := plugin.NewTerminalBridge(client, func(int, int) { <-unblock })
	input := make(keystrokes, 1)
	go func() { _ = bridge.CopyInput(input) }()

	go client.sendAll(
		"\x00{\"type\":\"resize\",\"cols\":80,\"rows\":24}",
		"\x00{\"type\":\"resize\",\"cols\":90,\"rows\":24}",
		"k",
	)
	select {
	case got := <-input:
		if got != "k" {
			t.Fatalf("keystroke = %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a slow resize blocked keystrokes")
	}
}

type gatedUpstream struct {
	open     chan struct{}
	received *atomic.Int64
}

func (g gatedUpstream) Write(p []byte) (int, error) {
	<-g.open
	g.received.Add(int64(len(p)))
	return len(p), nil
}

const pasteSize = 10 << 20

func sendPaste(client *pipeClient, sent chan<- struct{}) {
	chunk := strings.Repeat("x", 32<<10)
	for i := 0; i < pasteSize/len(chunk); i++ {
		client.sendAll(chunk)
	}
	close(sent)
	_ = client.inW.Close()
}

func TestTerminalBridgeBackpressuresALargePaste(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	upstream := gatedUpstream{open: make(chan struct{}), received: new(atomic.Int64)}
	bridge := plugin.NewTerminalBridge(client, nil)
	done := make(chan error, 1)
	go func() { done <- bridge.CopyInput(upstream) }()

	sent := make(chan struct{})
	go sendPaste(client, sent)
	select {
	case <-sent:
		t.Fatal("the whole paste was buffered while the upstream accepted nothing")
	case err := <-done:
		t.Fatalf("CopyInput ended while the upstream was busy: %v", err)
	case <-time.After(300 * time.Millisecond):
	}

	close(upstream.open)
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("CopyInput = %v, want a clean EOF", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("paste never finished")
	}
	if got := upstream.received.Load(); got != pasteSize {
		t.Fatalf("upstream received %d bytes, want %d", got, pasteSize)
	}
}

type countingEcho struct {
	out      io.Writer
	received *atomic.Int64
}

func (e countingEcho) Write(p []byte) (int, error) {
	if _, err := e.out.Write(p); err != nil {
		return 0, err
	}
	e.received.Add(int64(len(p)))
	return len(p), nil
}

func TestTerminalBridgeLetsAPasteThroughWhileOutputIsPaused(t *testing.T) {
	client := newPipeClient()
	client.discard = true
	defer client.cancel()
	bridge := plugin.NewTerminalBridge(client, nil)
	upstream := countingEcho{out: bridge.Output(), received: new(atomic.Int64)}
	done := make(chan error, 1)
	go func() { done <- bridge.CopyInput(upstream) }()

	client.send(t, "\x00{\"type\":\"pause\"}")
	go sendPaste(client, make(chan struct{}))
	select {
	case err := <-done:
		if !errors.Is(err, io.EOF) {
			t.Fatalf("CopyInput = %v, want a clean EOF", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a paste larger than the input backlog deadlocked against paused output")
	}
	if got := upstream.received.Load(); got != pasteSize {
		t.Fatalf("upstream received %d bytes, want %d", got, pasteSize)
	}
}

type panickingChannel struct{ recordingChannel }

func (*panickingChannel) Read([]byte) (int, error) { panic("upstream reader broke") }

func TestServeTerminalEndsWithAnErrorWhenTheUpstreamPanics(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	done := make(chan error, 1)
	go func() { done <- plugin.ServeTerminal(client, &panickingChannel{}) }()
	select {
	case err := <-done:
		if !errors.Is(err, plugin.ErrPanicked) {
			t.Fatalf("ServeTerminal after an upstream panic = %v, want ErrPanicked", err)
		}
	case <-time.After(time.Second):
		t.Fatal("ServeTerminal did not end after its upstream panicked")
	}
}

func TestTerminalBridgeKeepsResizingAfterAResizePanics(t *testing.T) {
	client := newPipeClient()
	defer client.cancel()
	sizes := make(chan [2]int, 2)
	panicked := make(chan struct{})
	bridge := plugin.NewTerminalBridge(client, func(cols, rows int) {
		if cols == 80 {
			close(panicked)
			panic("resize broke")
		}
		sizes <- [2]int{cols, rows}
	})
	go func() { _ = bridge.CopyInput(io.Discard) }()
	client.send(t, "\x00{\"type\":\"resize\",\"cols\":80,\"rows\":24}")
	<-panicked
	client.send(t, "\x00{\"type\":\"resize\",\"cols\":100,\"rows\":40}")
	select {
	case got := <-sizes:
		if got != [2]int{100, 40} {
			t.Fatalf("resize = %v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resizing stopped for good after one resize panicked")
	}
}
