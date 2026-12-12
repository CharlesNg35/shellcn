package redis

import (
	"errors"
	"io"
	"strings"
	"sync"

	"golang.org/x/term"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const keyInterrupt = 0x03

// cancelLine is what Ctrl+C becomes for x/term, which would otherwise treat it
// as end of input: jump to the end of the line, show ^C, and submit it, so the
// abandoned line stays visible and a fresh prompt follows, as in a shell.
const cancelLine = "\x1b[F^C\r"

// consoleCommand runs one console line and returns the text to print.
type consoleCommand func(command string) string

// runConsole is a line-editing REPL over the terminal panel: x/term provides
// cursor movement, history, UTF-8 editing and bracketed paste, and the panel's
// resize frames keep its wrapping in step with the browser.
func runConsole(client plugin.ClientStream, banner, prompt string, run consoleCommand) error {
	stdin, stdinW := io.Pipe()
	defer func() { _ = stdin.Close() }()
	size := &lineSize{}
	bridge := plugin.NewTerminalBridge(client, size.set)
	out := bridge.Output()
	keys := &interrupts{r: stdin}
	line := term.NewTerminal(consoleIO{Reader: keys, Writer: out}, prompt)
	size.attach(line)
	defer size.stop()
	line.History = skipCancelled{History: line.History, keys: keys}
	go func() { _ = stdinW.CloseWithError(bridge.CopyInput(stdinW)) }()

	if err := writeConsole(out, banner); err != nil {
		return err
	}
	for {
		text, err := line.ReadLine()
		if errors.Is(err, term.ErrPasteIndicator) {
			err = nil
		}
		if err != nil {
			if client.Context().Err() != nil {
				return nil
			}
			if errors.Is(err, io.EOF) {
				size.stop()
				return writeConsole(out, "\nBye.\n")
			}
			return err
		}
		if keys.cancelled(text) {
			continue
		}
		command := strings.TrimSpace(text)
		if strings.EqualFold(command, "exit") || strings.EqualFold(command, "quit") {
			size.stop()
			return writeConsole(out, "Bye.\n")
		}
		if command == "" {
			continue
		}
		if err := writeConsole(out, run(command)); err != nil {
			return err
		}
	}
}

// lineSize applies the panel's resizes to the line editor until the console
// ends. Resizes arrive on the bridge's own goroutine, and a late one would
// repaint the prompt after the farewell.
type lineSize struct {
	mu    sync.Mutex
	line  *term.Terminal
	ended bool
}

func (s *lineSize) attach(line *term.Terminal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.line = line
}

func (s *lineSize) set(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.line != nil && !s.ended {
		_ = s.line.SetSize(cols, rows)
	}
}

func (s *lineSize) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ended = true
}

type consoleIO struct {
	io.Reader
	io.Writer
}

// interrupts expands each Ctrl+C into cancelLine and counts the lines it
// cancels. x/term reads it from the ReadLine goroutine, which is also the only
// caller of cancelled and of the history hook, so it needs no locking.
type interrupts struct {
	r       io.Reader
	pending int
}

func (k *interrupts) Read(p []byte) (int, error) {
	grow := len(cancelLine)
	if len(p) < grow {
		return k.r.Read(p)
	}
	head := p[:len(p)/grow]
	n, err := k.r.Read(head)
	count := 0
	for _, b := range head[:n] {
		if b == keyInterrupt {
			count++
		}
	}
	if count == 0 {
		return n, err
	}
	k.pending += count
	end := n + count*(grow-1)
	for i, w := n-1, end; i >= 0; i-- {
		if head[i] == keyInterrupt {
			w -= grow
			copy(p[w:], cancelLine)
			continue
		}
		w--
		p[w] = head[i]
	}
	return end, err
}

// cancelled reports whether line was ended by Ctrl+C rather than Enter.
func (k *interrupts) cancelled(line string) bool {
	if k.pending == 0 || !strings.HasSuffix(line, "^C") {
		return false
	}
	k.pending--
	return true
}

// skipCancelled keeps Ctrl+C-cancelled lines out of the history.
type skipCancelled struct {
	term.History
	keys *interrupts
}

func (h skipCancelled) Add(entry string) {
	if h.keys.pending > 0 && strings.HasSuffix(entry, "^C") {
		return
	}
	h.History.Add(entry)
}

// writeConsole prints text with CRLF line endings, since the panel renders raw
// PTY semantics where a bare LF does not return the carriage.
func writeConsole(w io.Writer, text string) error {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	_, err := io.WriteString(w, normalized)
	return err
}
