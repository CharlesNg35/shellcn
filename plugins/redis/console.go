package redis

import (
	"errors"
	"io"
	"strings"

	"golang.org/x/term"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	keyInterrupt   = 0x03
	keyKillToEnd   = 0x0b
	keyKillToStart = 0x15
)

// consoleCommand runs one console line and returns the text to print.
type consoleCommand func(command string) string

// runConsole is a line-editing REPL over the terminal panel: x/term provides
// cursor movement, history, UTF-8 editing and bracketed paste, and the panel's
// resize frames keep its wrapping in step with the browser.
func runConsole(client plugin.ClientStream, banner, prompt string, run consoleCommand) error {
	stdin, stdinW := io.Pipe()
	defer func() { _ = stdin.Close() }()
	var line *term.Terminal
	bridge := plugin.NewTerminalBridge(client, func(cols, rows int) { _ = line.SetSize(cols, rows) })
	out := bridge.Output()
	line = term.NewTerminal(consoleIO{Reader: interruptAsKill{r: stdin}, Writer: out}, prompt)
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
				return writeConsole(out, "\nBye.\n")
			}
			return err
		}
		command := strings.TrimSpace(text)
		if strings.EqualFold(command, "exit") || strings.EqualFold(command, "quit") {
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

type consoleIO struct {
	io.Reader
	io.Writer
}

// interruptAsKill turns Ctrl+C into "kill the whole line": x/term would treat
// it as end of input and close the console.
type interruptAsKill struct{ r io.Reader }

func (k interruptAsKill) Read(p []byte) (int, error) {
	if len(p) < 2 {
		return k.r.Read(p)
	}
	half := p[:len(p)/2]
	n, err := k.r.Read(half)
	interrupts := 0
	for _, b := range half[:n] {
		if b == keyInterrupt {
			interrupts++
		}
	}
	if interrupts == 0 {
		return n, err
	}
	end := n + interrupts
	for i, w := n-1, end-1; i >= 0; i-- {
		if half[i] == keyInterrupt {
			p[w-1], p[w] = keyKillToEnd, keyKillToStart
			w -= 2
			continue
		}
		p[w] = half[i]
		w--
	}
	return end, err
}

// writeConsole prints text with CRLF line endings, since the panel renders raw
// PTY semantics where a bare LF does not return the carriage.
func writeConsole(w io.Writer, text string) error {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	_, err := io.WriteString(w, normalized)
	return err
}
