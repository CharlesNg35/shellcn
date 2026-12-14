package redis

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"golang.org/x/term"
	"golang.org/x/text/unicode/norm"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const keyInterrupt = 0x03

// cancelLine is what Ctrl+C becomes for x/term, which would otherwise treat it
// as end of input: jump to the end of the line, show ^C, and submit it, so the
// abandoned line stays visible and a fresh prompt follows, as in a shell.
const cancelLine = "\x1b[F^C\r"

// asker puts a held-back command to the user and reports whether they
// confirmed it.
type asker func(held confirmationError) bool

// turn is what a console line may do besides print: ask the user, and report
// that it changed the data so the connection's other panels refresh.
type turn struct {
	ask     asker
	changed func()
}

// consoleHandler runs console lines and completes them on Tab. complete
// returns the new line and cursor plus text to print above the prompt.
type consoleHandler struct {
	run      func(command string, t turn) string
	complete func(line string, pos int) (string, int, string)
	// dialog asks through the panel's confirmation dialog (its manifest
	// declares TerminalConfig.Confirm) instead of a prompt on the line.
	dialog bool
}

// runConsole is a line-editing REPL over the terminal panel: x/term provides
// cursor movement, history, UTF-8 editing and bracketed paste, and the panel's
// resize frames keep its wrapping in step with the browser.
func runConsole(client plugin.ClientStream, banner, prompt string, h consoleHandler) error {
	input := newConsoleInput()
	defer input.CloseWithError(nil)
	size := &lineSize{}
	bridge := plugin.NewTerminalBridge(client, size.set)
	out := bridge.Output()
	keys := &interrupts{r: input}
	tabs := &tabWatch{r: keys}
	var history *skipCancelled
	var line *term.Terminal
	// newLine starts a line editor; a fresh one drops whatever the previous
	// one had read past the end of its last line.
	newLine := func(p string) *term.Terminal {
		next := term.NewTerminal(consoleIO{Reader: tabs, Writer: out}, p)
		if history == nil {
			history = &skipCancelled{History: next.History, keys: keys}
		}
		next.History = history
		size.attach(next)
		return next
	}
	line = newLine(prompt)
	line.SetBracketedPasteMode(true)
	defer size.stop()
	if h.complete != nil {
		// x/term copies the whole line for every key it offers the callback,
		// which turns a large paste quadratic; so the callback is armed only
		// when input holds a Tab, and disarms itself once it has handled it.
		complete := func(text string, pos int, key rune) (string, int, bool) {
			if key != '\t' {
				return "", 0, false
			}
			if !tabs.took() {
				line.AutoCompleteCallback = nil
			}
			next, at, show := h.complete(text, pos)
			if show != "" {
				_ = writeConsole(line, show+"\n")
			}
			return next, at, true
		}
		tabs.onTab = func() { line.AutoCompleteCallback = complete }
	}
	askInDialog := func(held confirmationError) bool {
		if err := writeConsole(out, ansiYellow+held.message+ansiReset+"\n"+dim("Waiting for your answer in the dialog; Ctrl+C cancels.")+"\n"); err != nil {
			return false
		}
		ok, err := bridge.Confirm(client.Context(), plugin.TerminalConfirm{
			Title:   "Run " + held.name + "?",
			Message: held.message,
			Command: escapeReply(held.line, false),
			Button:  "Run " + held.name,
			Phrase:  held.phrase,
			Danger:  held.danger,
		})
		return err == nil && ok
	}
	ask := func(held confirmationError) bool {
		if h.dialog {
			return askInDialog(held)
		}
		question := held.message + "\n"
		answer := "Run it? [y/N] "
		if held.phrase != "" {
			answer = "Type " + ansiBold + held.phrase + ansiReset + " to run it: "
		}
		if err := writeConsole(out, ansiYellow+question+ansiReset); err != nil {
			return false
		}
		// Only what is typed after the question counts as the answer: the
		// rest of a pasted script or keys typed ahead must not confirm it.
		input.fence(bridge.InputReceived())
		keys.pending, tabs.pending = 0, 0
		history.skip = true
		line = newLine(answer)
		reply, err := line.ReadLine()
		history.skip = false
		line = newLine(prompt)
		keys.pending, tabs.pending = 0, 0
		if errors.Is(err, term.ErrPasteIndicator) || input.pastedSinceFence() {
			_ = writeConsole(out, ansiDim+"A pasted answer does not confirm; type it."+ansiReset+"\n")
			return false
		}
		if err != nil || keys.cancelled(reply) {
			return false
		}
		if held.phrase != "" {
			return canonicalPhrase(reply) == canonicalPhrase(held.phrase)
		}
		reply = strings.ToLower(strings.TrimSpace(reply))
		return reply == "y" || reply == "yes"
	}
	plugin.Go("redis console input", func() {
		input.CloseWithError(plugin.Safely("redis console input", func() error { return bridge.CopyInput(input) }))
	})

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
		if strings.ContainsRune(text, oversizeMark) {
			if err := writeConsole(out, fmt.Sprintf("%sA pasted line longer than %d bytes was not run.%s\n", ansiDim, maxPastedLine, ansiReset)); err != nil {
				return err
			}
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
		changed := false
		reply := h.run(command, turn{ask: ask, changed: func() { changed = true }})
		if err := writeConsole(out, reply); err != nil {
			return err
		}
		if !changed {
			continue
		}
		if err := bridge.Changed(); err != nil {
			return err
		}
	}
}

// lineSize applies the panel's resizes to the line editor until the console
// ends. Resizes arrive on the bridge's own goroutine, and a late one would
// repaint the prompt after the farewell.
type lineSize struct {
	mu         sync.Mutex
	line       *term.Terminal
	cols, rows int
	ended      bool
}

func (s *lineSize) attach(line *term.Terminal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.line = line
	if s.cols > 0 {
		_ = line.SetSize(s.cols, s.rows)
	}
}

func (s *lineSize) set(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cols, s.rows = cols, rows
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

// tabWatch counts the Tabs in the input before x/term reads them. x/term
// reads on the goroutine that handles keys, so onTab may arm the line's
// callback, which takes one Tab back for each it handles.
type tabWatch struct {
	r       io.Reader
	onTab   func()
	pending int
}

func (w *tabWatch) Read(p []byte) (int, error) {
	n, err := w.r.Read(p)
	if tabs := bytes.Count(p[:n], []byte{'\t'}); tabs > 0 && w.onTab != nil {
		w.pending += tabs
		w.onTab()
	}
	return n, err
}

// took records one Tab handled and reports whether more are on the way.
func (w *tabWatch) took() bool {
	w.pending = max(w.pending-1, 0)
	return w.pending > 0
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

// skipCancelled keeps Ctrl+C-cancelled lines and confirmation answers out of
// the history.
type skipCancelled struct {
	term.History
	keys *interrupts
	skip bool
}

func (h *skipCancelled) Add(entry string) {
	if h.skip || (h.keys.pending > 0 && strings.HasSuffix(entry, "^C")) {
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

// canonicalPhrase compares a typed confirmation the way the confirm dialog
// does: trimmed and NFC-normalized, otherwise exact.
func canonicalPhrase(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}
