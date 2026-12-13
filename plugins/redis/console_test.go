package redis

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/term"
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
	var ran []string
	out := runHandler(t, consoleHandler{run: func(command string, _ asker) string {
		ran = append(ran, command)
		return "ok:" + command + "\nline2"
	}}, frames...)
	return ran, out
}

func runHandler(t *testing.T, h consoleHandler, frames ...string) string {
	t.Helper()
	readers := make([]io.Reader, len(frames))
	for i, f := range frames {
		readers[i] = strings.NewReader(f)
	}
	client := &consoleClient{in: io.MultiReader(readers...), ctx: context.Background()}
	done := make(chan error, 1)
	go func() {
		done <- runConsole(client, "hello\n", "redis:0> ", h)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runConsole: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("console did not finish")
	}
	return client.output()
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

func TestConsoleCtrlCCancelsLineLikeAShell(t *testing.T) {
	ran, out := runScript(t,
		"FLUSHALL", "\x1b[D\x1b[D", "\x03",
		"PING\r",
		"\x1b[A", "\x1b[A", "\r",
		"exit\r",
	)
	if strings.Join(ran, "|") != "PING|PING" {
		t.Fatalf("commands = %q, want the cancelled line neither run nor kept in history", ran)
	}
	if !strings.Contains(out, "FLUSHALL") || !strings.Contains(out, "^C\r\nredis:0> PING") {
		t.Fatalf("Ctrl+C should echo ^C after the line and show a new prompt: %q", out)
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

func TestLineSizeIgnoresResizesAfterTheConsoleEnds(t *testing.T) {
	var out strings.Builder
	line := term.NewTerminal(consoleIO{Reader: strings.NewReader(""), Writer: &out}, "redis:0> ")
	size := &lineSize{}
	size.attach(line)
	if _, err := line.ReadLine(); !errors.Is(err, io.EOF) {
		t.Fatalf("ReadLine: %v", err)
	}
	out.Reset()
	size.stop()
	size.set(40, 30)
	if out.Len() != 0 {
		t.Fatalf("a resize after the console ended repainted: %q", out.String())
	}
}

func TestInterruptsExpandInPlace(t *testing.T) {
	r := &interrupts{r: strings.NewReader("a\x03b\x03")}
	buf := make([]byte, 64)
	n, _ := r.Read(buf)
	if got := string(buf[:n]); got != "a"+cancelLine+"b"+cancelLine {
		t.Fatalf("got %q", got)
	}
	if r.pending != 2 {
		t.Fatalf("pending = %d, want 2", r.pending)
	}
}

func TestConsoleKeepsReadingControlsWhileOutputIsPaused(t *testing.T) {
	ran, _ := runScript(t,
		"\x00{\"type\":\"pause\"}",
		"a",
		"b",
		"\x00{\"type\":\"resume\"}",
		"\r",
		"exit\r",
	)
	if strings.Join(ran, "|") != "ab" {
		t.Fatalf("commands = %q, want [ab]", ran)
	}
}

func TestConsoleAsksBeforeADangerousCommandAndKeepsAnswersOutOfHistory(t *testing.T) {
	var ran []string
	h := consoleHandler{run: func(command string, ask asker) string {
		if strings.HasPrefix(command, "FLUSHDB") && !ask(confirmationError{message: "FLUSHDB is a dangerous command.", phrase: "FLUSHDB"}) {
			return "Cancelled."
		}
		ran = append(ran, command)
		return "OK"
	}}
	out := runHandler(t, h,
		"FLUSHDB\r", "y\r",
		"FLUSHDB\r", " FLUSHDB \r",
		"\x1b[A", "\x1b[A", "\r", "no\r",
		"exit\r",
	)
	if strings.Join(ran, "|") != "FLUSHDB" {
		t.Fatalf("ran %q: only the second FLUSHDB was confirmed with yes", ran)
	}
	if !strings.Contains(out, "Type \x1b[1mFLUSHDB\x1b[0m to run it: ") || !strings.Contains(out, "Cancelled.") {
		t.Fatalf("no typed confirmation prompt: %q", out)
	}
	if strings.Contains(out, "redis:0>  FLUSHDB ") {
		t.Fatalf("the answer was recalled from history: %q", out)
	}
}

func TestConsoleTabCompletesAndPrintsSyntax(t *testing.T) {
	var ran []string
	h := consoleHandler{
		run: func(command string, _ asker) string {
			ran = append(ran, command)
			return ""
		},
		complete: testTable().completeLine,
	}
	out := runHandler(t, h, "hg", "\t", "al", "\t", "\t", "\r", "exit\r")
	if len(ran) != 1 || strings.TrimSpace(ran[0]) != "HGETALL" {
		t.Fatalf("ran %q, want the completed command", ran)
	}
	if !strings.Contains(out, "HGETALL key") || !strings.Contains(out, "Returns all fields and values") {
		t.Fatalf("Tab after a complete command should print its syntax: %q", out)
	}
}
