package plugin_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// promptClient is a browser side the test types into and reads from.
type promptClient struct {
	in     chan []byte
	mu     sync.Mutex
	out    []byte
	wrote  chan struct{}
	ctx    context.Context
	cancel context.CancelFunc
}

func newPromptClient() *promptClient {
	ctx, cancel := context.WithCancel(context.Background())
	return &promptClient{in: make(chan []byte, 8), wrote: make(chan struct{}, 64), ctx: ctx, cancel: cancel}
}

func (c *promptClient) Read(p []byte) (int, error) {
	select {
	case frame := <-c.in:
		return copy(p, frame), nil
	case <-c.ctx.Done():
		return 0, io.EOF
	}
}

func (c *promptClient) Write(p []byte) (int, error) {
	c.mu.Lock()
	c.out = append(c.out, p...)
	c.mu.Unlock()
	c.wrote <- struct{}{}
	return len(p), nil
}
func (c *promptClient) Close() error             { return nil }
func (c *promptClient) Context() context.Context { return c.ctx }

var confirmOSC = regexp.MustCompile(fmt.Sprintf("\x1b\\]%d;([A-Za-z0-9+/=]+)\x07", plugin.TerminalConfirmOSC))

type confirmFrame struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Phrase  string `json:"phrase"`
	Settled bool   `json:"settled"`
}

func (c *promptClient) frames(t *testing.T) []confirmFrame {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []confirmFrame
	for _, m := range confirmOSC.FindAllSubmatch(c.out, -1) {
		raw, err := base64.StdEncoding.DecodeString(string(m[1]))
		if err != nil {
			t.Fatal(err)
		}
		var f confirmFrame
		if err := json.Unmarshal(raw, &f); err != nil {
			t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

func (c *promptClient) answer(msg map[string]any) {
	raw, _ := json.Marshal(msg)
	c.in <- append([]byte{0}, raw...)
}

// startConfirm runs Confirm with the bridge reading input, and returns the
// prompt the panel received.
func startConfirm(t *testing.T, req plugin.TerminalConfirm) (*promptClient, confirmFrame, chan bool) {
	t.Helper()
	client := newPromptClient()
	t.Cleanup(client.cancel)
	bridge := plugin.NewTerminalBridge(client, nil)
	go func() { _ = bridge.CopyInput(io.Discard) }()
	result := make(chan bool, 1)
	go func() {
		ok, _ := bridge.Confirm(context.Background(), req)
		result <- ok
	}()
	select {
	case <-client.wrote:
	case <-time.After(5 * time.Second):
		t.Fatal("no prompt was written")
	}
	frames := client.frames(t)
	if len(frames) != 1 || frames[0].ID == "" || frames[0].Title != req.Title || frames[0].Settled {
		t.Fatalf("prompt frames = %+v", frames)
	}
	return client, frames[0], result
}

func waitResult(t *testing.T, result chan bool) bool {
	t.Helper()
	select {
	case ok := <-result:
		return ok
	case <-time.After(5 * time.Second):
		t.Fatal("Confirm did not return")
		return false
	}
}

func TestConfirmIsAnsweredOnlyByItsOwnControlFrame(t *testing.T) {
	client, prompt, result := startConfirm(t, plugin.TerminalConfirm{Title: "SET changes data."})
	client.in <- []byte("y\r")
	client.answer(map[string]any{"type": "confirm", "id": "guessed", "ok": true})
	select {
	case <-result:
		t.Fatal("keystrokes or a wrong id answered the prompt")
	case <-time.After(100 * time.Millisecond):
	}
	client.answer(map[string]any{"type": "confirm", "id": prompt.ID, "ok": true})
	if !waitResult(t, result) {
		t.Fatal("the prompt's own answer should confirm")
	}
	frames := client.frames(t)
	if last := frames[len(frames)-1]; !last.Settled || last.ID != prompt.ID {
		t.Fatalf("the prompt should be settled after the answer: %+v", frames)
	}
}

func TestConfirmChecksTheTypedPhrase(t *testing.T) {
	client, prompt, result := startConfirm(t, plugin.TerminalConfirm{Title: "FLUSHALL", Phrase: "FLUSHALL", Danger: true})
	if prompt.Phrase != "FLUSHALL" {
		t.Fatalf("phrase = %q", prompt.Phrase)
	}
	client.answer(map[string]any{"type": "confirm", "id": prompt.ID, "ok": true, "phrase": "flushall"})
	if waitResult(t, result) {
		t.Fatal("a wrong phrase must not confirm")
	}

	client, prompt, result = startConfirm(t, plugin.TerminalConfirm{Title: "FLUSHALL", Phrase: "FLUSHALL", Danger: true})
	client.answer(map[string]any{"type": "confirm", "id": prompt.ID, "ok": true, "phrase": " FLUSHALL "})
	if !waitResult(t, result) {
		t.Fatal("the phrase, trimmed, should confirm")
	}
}

func TestConfirmCancelledOrAbandonedIsNo(t *testing.T) {
	client, prompt, result := startConfirm(t, plugin.TerminalConfirm{Title: "DEL k"})
	client.answer(map[string]any{"type": "confirm", "id": prompt.ID, "ok": false})
	if waitResult(t, result) {
		t.Fatal("cancel must not confirm")
	}

	client, _, result = startConfirm(t, plugin.TerminalConfirm{Title: "DEL k"})
	client.cancel()
	if waitResult(t, result) {
		t.Fatal("a closed client must not confirm")
	}
}

func TestConfirmFramesStaySmall(t *testing.T) {
	long := strings.Repeat("é", 5000)
	client, _, result := startConfirm(t, plugin.TerminalConfirm{Title: "Run SET?", Message: long, Command: long})
	client.mu.Lock()
	m := confirmOSC.FindSubmatch(client.out)
	client.mu.Unlock()
	if m == nil || len(m[1]) > plugin.TerminalConfirmMaxFrame {
		t.Fatalf("frame is %d bytes, over %d", len(m[1]), plugin.TerminalConfirmMaxFrame)
	}
	frames := client.frames(t)
	client.answer(map[string]any{"type": "confirm", "id": frames[0].ID, "ok": false})
	waitResult(t, result)

	bridge := plugin.NewTerminalBridge(newPromptClient(), nil)
	if _, err := bridge.Confirm(context.Background(), plugin.TerminalConfirm{Title: "x", Phrase: strings.Repeat("a", 201)}); err == nil {
		t.Fatal("an oversized phrase should be refused")
	}
}

func TestConfirmShrinksAFrameThatEscapingWouldGrowPastTheCap(t *testing.T) {
	hostile := strings.Repeat("\x01<", 3000)
	client, _, result := startConfirm(t, plugin.TerminalConfirm{Title: "Run SET?", Message: hostile, Command: hostile})
	client.mu.Lock()
	m := confirmOSC.FindSubmatch(client.out)
	client.mu.Unlock()
	if m == nil || len(m[1]) > plugin.TerminalConfirmMaxFrame {
		t.Fatalf("the prompt must be sent within %d bytes", plugin.TerminalConfirmMaxFrame)
	}
	raw, _ := base64.StdEncoding.DecodeString(string(m[1]))
	if strings.Contains(string(raw), `\u003c`) || !strings.Contains(string(raw), "<") {
		t.Fatal("< must reach the panel unescaped")
	}
	client.answer(map[string]any{"type": "confirm", "id": client.frames(t)[0].ID, "ok": false})
	waitResult(t, result)
}

func TestCtrlCOrCtrlDCancelsAPendingPrompt(t *testing.T) {
	for _, key := range []string{"\x03", "\x04"} {
		client, _, result := startConfirm(t, plugin.TerminalConfirm{Title: "DEL k"})
		client.in <- []byte(key)
		if waitResult(t, result) {
			t.Fatalf("%q must cancel, never confirm", key)
		}
	}
}
