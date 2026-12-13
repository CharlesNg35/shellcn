package redis

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func readAll(t *testing.T, in *consoleInput) string {
	t.Helper()
	in.CloseWithError(nil)
	out, err := io.ReadAll(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// settled ends the settle time, leaving the received-bytes fence alone.
func settled(in *consoleInput) { in.settle = time.Time{} }

func TestConsoleInputFenceDropsWhatArrivedBeforeIt(t *testing.T) {
	in := newConsoleInput()
	_, _ = in.Write([]byte("abc"))
	in.fence(5)
	settled(in)
	_, _ = in.Write([]byte("de"))
	_, _ = in.Write([]byte("fg"))
	if got := readAll(t, in); got != "fg" {
		t.Fatalf("read %q: input received before the fence must be gone, read or not", got)
	}
}

func TestConsoleInputDrainsAPasteOpenAtTheFence(t *testing.T) {
	in := newConsoleInput()
	_, _ = in.Write([]byte("\x1b[2"))
	in.fence(3)
	settled(in)
	_, _ = in.Write([]byte("00~y\r\x1b[20"))
	_, _ = in.Write([]byte("1~n\r"))
	if got := readAll(t, in); got != "n\r" || in.pastedSinceFence() {
		t.Fatalf("read %q, pasted %v", got, in.pastedSinceFence())
	}
}

func TestConsoleInputDropsInputArrivingWhileThePromptSettles(t *testing.T) {
	in := newConsoleInput()
	in.fence(0)
	_, _ = in.Write([]byte("y\r\x1b[200~ab"))
	settled(in)
	_, _ = in.Write([]byte("c\x1b[201~n\r"))
	if got := readAll(t, in); got != "n\r" {
		t.Fatalf("read %q", got)
	}
}

func TestConsoleInputReportsAPasteAfterTheFence(t *testing.T) {
	in := newConsoleInput()
	in.fence(0)
	settled(in)
	_, _ = in.Write([]byte("\x1b[200~y\x1b[201~\r"))
	if !in.pastedSinceFence() {
		t.Fatal("a paste after the fence is not reported")
	}
	in.fence(in.offset)
	if in.pastedSinceFence() {
		t.Fatal("a new fence starts clean")
	}
}

func TestConsoleInputMarksAnOversizePastedLineAndDropsNUL(t *testing.T) {
	in := newConsoleInput()
	long := bytes.Repeat([]byte("é"), maxPastedLine)
	_, _ = in.Write([]byte("a\x00b\x1b[200~"))
	_, _ = in.Write(long)
	_, _ = in.Write([]byte("\rok\x1b[201~"))
	want := "ab\x1b[200~" + string(long[:maxPastedLine]) + "\x00\rok\x1b[201~"
	if got := readAll(t, in); got != want {
		t.Fatalf("read %d bytes, want %d", len(got), len(want))
	}
}

func TestConsoleRefusesAnOversizePastedLine(t *testing.T) {
	c := startConsole(t)
	c.send(pasteStart + "SET k " + strings.Repeat("v", maxPastedLine) + " NX\r" + pasteEnd)
	c.waitFor("longer than 4096 bytes was not run", 1)
	ran, _ := c.finish()
	if len(ran) != 0 {
		t.Fatalf("ran %q: a cut command does something else", ran)
	}
}

// x/term reads input in chunks of at most 42 bytes through interrupts, so a
// pasted line can end anywhere in a chunk: wherever it ends, the rest of the
// paste must not answer the prompt it raised.
func TestConsoleIgnoresPastedAnswersAtEveryReadBoundary(t *testing.T) {
	saved := answerSettle
	answerSettle = 0
	t.Cleanup(func() { answerSettle = saved })
	forms := map[string]func(string) string{
		"bracketed": func(s string) string { return pasteStart + s + pasteEnd },
		"CR":        func(s string) string { return s },
		"LF":        func(s string) string { return strings.ReplaceAll(s, "\r", "\n") },
		"CRLF":      func(s string) string { return strings.ReplaceAll(s, "\r", "\r\n") },
	}
	prompts := map[string]struct{ line, answer, prompt string }{
		"y/N":          {"SET zz:k ", "y", yesNo},
		"typed phrase": {"CONFIG SET maxmemory-samples 7", "CONFIG SET", "to run it: "},
	}
	chunk := 256 / len(cancelLine)
	for form, wrap := range forms {
		for kind, p := range prompts {
			for pad := 0; pad <= 2*chunk; pad++ {
				name := fmt.Sprintf("%s/%s/%d", form, kind, pad)
				filler := strings.Repeat("v", pad)
				if kind == "typed phrase" {
					filler = strings.Repeat(" ", pad)
				}
				c := startConsole(t)
				c.send(wrap(p.line + filler + "\r" + p.answer + "\r"))
				c.waitFor(p.prompt, 1)
				c.send("\r")
				c.waitFor("Cancelled.", 1)
				if ran, out := c.finish(); len(ran) != 0 {
					t.Fatalf("%s: the paste answered its own prompt, ran %q\n%q", name, ran, out)
				}
			}
		}
	}
}
