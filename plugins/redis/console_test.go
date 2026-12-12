package redis

import (
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

type consoleClient struct {
	in  io.Reader
	mu  sync.Mutex
	out strings.Builder
	ctx context.Context
}

func (c *consoleClient) Read(p []byte) (int, error) { return c.in.Read(p) }

func (c *consoleClient) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}
func (c *consoleClient) Close() error             { return nil }
func (c *consoleClient) Context() context.Context { return c.ctx }

func (c *consoleClient) output() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

// runScript feeds each frame to the console as one WebSocket message and
// returns the commands it ran and what it printed.
func runScript(t *testing.T, frames ...string) ([]string, string) {
	t.Helper()
	readers := make([]io.Reader, len(frames))
	for i, f := range frames {
		readers[i] = strings.NewReader(f)
	}
	client := &consoleClient{in: io.MultiReader(readers...), ctx: context.Background()}
	var ran []string
	done := make(chan error, 1)
	go func() {
		done <- runConsole(client, "hello\n", "redis:0> ", func(command string) string {
			ran = append(ran, command)
			return "ok:" + command + "\nline2"
		})
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runConsole: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("console did not finish")
	}
	return ran, client.output()
}

func TestConsoleHandlesUTF8AndArrowKeys(t *testing.T) {
	ran, _ := runScript(t,
		"SET k é漢",
		"\r",
		"GET k",
		"\x1b[D\x1b[D\x1b[D", "X",
		"\r",
		"\x1b[A", "\x1b[A", "\r",
		"exit\r",
	)
	want := []string{"SET k é漢", "GEXT k", "SET k é漢"}
	if strings.Join(ran, "|") != strings.Join(want, "|") {
		t.Fatalf("commands = %q, want %q", ran, want)
	}
}

func TestConsoleBackspaceRemovesWholeRune(t *testing.T) {
	ran, _ := runScript(t, "GET é", "\x7f", "x\r", "quit\r")
	if len(ran) != 1 || ran[0] != "GET x" {
		t.Fatalf("commands = %q, want [GET x]", ran)
	}
}

func TestConsoleCtrlCClearsLineWithoutExiting(t *testing.T) {
	ran, _ := runScript(t, "FLUSHALL", "\x03", "PING\r", "exit\r")
	if len(ran) != 1 || ran[0] != "PING" {
		t.Fatalf("commands = %q, want [PING]", ran)
	}
}

func TestConsoleSkipsControlFramesAndRunsPastedLines(t *testing.T) {
	ran, out := runScript(t,
		"\x00{\"type\":\"resize\",\"cols\":100,\"rows\":30}",
		"\x1b[200~PING\rECHO hi\r\x1b[201~",
		"\x04",
	)
	if strings.Join(ran, "|") != "PING|ECHO hi" {
		t.Fatalf("commands = %q", ran)
	}
	if !strings.Contains(out, "ok:PING\r\nline2") {
		t.Fatalf("output lines not CRLF-terminated: %q", out)
	}
	if !strings.HasSuffix(out, "Bye.\r\n") {
		t.Fatalf("Ctrl+D should close with Bye: %q", out)
	}
}

func TestInterruptAsKillExpandsInPlace(t *testing.T) {
	r := interruptAsKill{r: strings.NewReader("a\x03b\x03")}
	buf := make([]byte, 64)
	n, _ := r.Read(buf)
	if got := string(buf[:n]); got != "a\x0b\x15b\x0b\x15" {
		t.Fatalf("got %q", got)
	}
}
