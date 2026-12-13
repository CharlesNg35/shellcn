package redis

import (
	"context"
	"errors"
	"io"
	"os"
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

func TestMain(m *testing.M) {
	answerSettle = 200 * time.Millisecond
	os.Exit(m.Run())
}

// liveConsole drives a console the way a person does: each frame is sent
// only after the console has shown what the test waits for.
type liveConsole struct {
	t      *testing.T
	in     *io.PipeWriter
	client *consoleClient
	done   chan error
	ran    []string
	mu     sync.Mutex
}

func startConsole(t *testing.T) *liveConsole {
	t.Helper()
	return startConsoleWith(t, false)
}

func startConsoleWith(t *testing.T, dialog bool) *liveConsole {
	t.Helper()
	r, w := io.Pipe()
	c := &liveConsole{t: t, in: w, client: &consoleClient{in: r, ctx: context.Background()}, done: make(chan error, 1)}
	h := consoleHandler{run: func(command string, ask asker) string {
		held := confirmationError{message: command + " changes data."}
		if strings.HasPrefix(command, "CONFIG SET") || strings.HasPrefix(command, "FLUSHDB") {
			name := "CONFIG SET"
			if strings.HasPrefix(command, "FLUSHDB") {
				name = "FLUSHDB"
			}
			held = confirmationError{message: name + " is a dangerous command.", phrase: name, danger: true}
		}
		held.name, held.line = strings.Fields(command)[0], command
		if !strings.HasPrefix(command, "GET") && !ask(held) {
			return "Cancelled."
		}
		c.mu.Lock()
		c.ran = append(c.ran, command)
		c.mu.Unlock()
		return "OK"
	}, dialog: dialog}
	go func() { c.done <- runConsole(c.client, "hello\n", "redis:0> ", h) }()
	c.waitFor("redis:0> ", 1)
	return c
}

func (c *liveConsole) send(frames ...string) {
	c.t.Helper()
	for _, f := range frames {
		if _, err := c.in.Write([]byte(f)); err != nil {
			c.t.Fatal(err)
		}
	}
}

// answer sends frames once the prompt has settled, as a person reading it
// would.
func (c *liveConsole) answer(frames ...string) {
	c.t.Helper()
	time.Sleep(answerSettle + 5*time.Millisecond)
	c.send(frames...)
}

func (c *liveConsole) waitFor(text string, count int) {
	c.t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for strings.Count(c.client.output(), text) < count {
		if time.Now().After(deadline) {
			c.t.Fatalf("waited for %d× %q in %q", count, text, c.client.output())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func (c *liveConsole) finish() ([]string, string) {
	c.t.Helper()
	c.send("exit\r")
	select {
	case err := <-c.done:
		if err != nil {
			c.t.Fatalf("runConsole: %v", err)
		}
	case <-time.After(2 * time.Second):
		c.t.Fatal("console did not finish")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ran, c.client.output()
}

const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
	yesNo      = "Run it? [y/N] "
)

func TestConsoleAsksBeforeADangerousCommandAndKeepsAnswersOutOfHistory(t *testing.T) {
	c := startConsole(t)
	c.send("FLUSHDB\r")
	c.waitFor("to run it: ", 1)
	c.answer("y\r")
	c.waitFor("Cancelled.", 1)
	c.send("FLUSHDB\r")
	c.waitFor("to run it: ", 2)
	c.answer(" FLUSHDB \r")
	c.waitFor("OK", 1)
	c.send("\x1b[A", "\x1b[A", "\r")
	c.waitFor("to run it: ", 3)
	c.answer("no\r")
	c.waitFor("Cancelled.", 2)
	ran, out := c.finish()
	if strings.Join(ran, "|") != "FLUSHDB" {
		t.Fatalf("ran %q: only the second FLUSHDB was confirmed with its name", ran)
	}
	if !strings.Contains(out, "Type \x1b[1mFLUSHDB\x1b[0m to run it: ") {
		t.Fatalf("no typed confirmation prompt: %q", out)
	}
	if strings.Contains(out, "redis:0>  FLUSHDB ") {
		t.Fatalf("the answer was recalled from history: %q", out)
	}
}

func TestConsoleIgnoresAnswersPastedOrTypedBeforeThePrompt(t *testing.T) {
	cases := map[string]struct {
		frames []string
		prompt string
	}{
		"paste carrying its own yes":          {[]string{pasteStart + "SET zz:paste 1\ry\r" + pasteEnd}, yesNo},
		"paste carrying the typed phrase":     {[]string{pasteStart + "CONFIG SET maxmemory-samples 7\rCONFIG SET\r" + pasteEnd}, "to run it: "},
		"type-ahead in the same frame":        {[]string{"SET zz:ahead 1\ry\r"}, yesNo},
		"type-ahead in frames before the ask": {[]string{"SET zz:ahead 1\r", "y", "\r"}, yesNo},
		"answer racing the prompt":            {[]string{"SET zz:ahead 1\r", pasteStart + "y\r" + pasteEnd + "y\r"}, yesNo},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			c := startConsole(t)
			c.send(tc.frames...)
			c.waitFor(tc.prompt, 1)
			c.answer("\r")
			c.waitFor("Cancelled.", 1)
			c.send("GET k\r")
			c.waitFor("OK", 1)
			ran, _ := c.finish()
			if strings.Join(ran, "|") != "GET k" {
				t.Fatalf("ran %q: an answer sent before the prompt confirmed", ran)
			}
		})
	}
}

func TestConsoleDropsTheRestOfAPasteStillArrivingAtThePrompt(t *testing.T) {
	c := startConsole(t)
	c.send(pasteStart + "SET zz:paste 1\r")
	c.waitFor(yesNo, 1)
	c.answer("y\r" + pasteEnd)
	c.send("\r")
	c.waitFor("Cancelled.", 1)
	ran, _ := c.finish()
	if len(ran) != 0 {
		t.Fatalf("ran %q: the rest of the paste answered the prompt", ran)
	}
}

func TestConsoleRefusesAPastedAnswer(t *testing.T) {
	for name, answer := range map[string][]string{
		"ended by a pasted Enter": {pasteStart + "y\r" + pasteEnd},
		"ended by a typed Enter":  {pasteStart + "y" + pasteEnd, "\r"},
	} {
		t.Run(name, func(t *testing.T) {
			c := startConsole(t)
			c.send("SET k 1\r")
			c.waitFor(yesNo, 1)
			c.answer(answer...)
			c.waitFor("A pasted answer does not confirm", 1)
			c.send("SET k 2\r")
			c.waitFor(yesNo, 2)
			c.answer("y\r")
			c.waitFor("OK", 1)
			ran, _ := c.finish()
			if strings.Join(ran, "|") != "SET k 2" {
				t.Fatalf("ran %q, want only the typed confirmation", ran)
			}
		})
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
