package plugin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// TerminalConfirmOSC is the OSC number a TerminalBridge uses to open and settle
// a confirmation dialog in a terminal panel that declares
// TerminalConfig.Confirm. The payload is base64 JSON, so no text in it can end
// the sequence early.
const TerminalConfirmOSC = 7787

// TerminalConfirm is what the confirmation dialog shows. With a Phrase the user
// must type it to confirm, as for a critical action.
type TerminalConfirm struct {
	Title   string `json:"title"`
	Message string `json:"message,omitempty"`
	// Command is the command line the dialog shows in monospace.
	Command string `json:"command,omitempty"`
	// Button labels the confirm button; empty means "Run".
	Button string `json:"button,omitempty"`
	Phrase string `json:"phrase,omitempty"`
	// Danger marks an irreversible command: the dialog uses the danger tone.
	Danger bool `json:"danger,omitempty"`
}

// Bounds on what a dialog shows, so a frame stays small: the panel ignores
// frames over TerminalConfirmMaxFrame bytes.
const (
	maxConfirmTitle  = 200
	maxConfirmText   = 2000
	maxConfirmPhrase = 200
	// TerminalConfirmMaxFrame is the largest OSC payload the panel accepts.
	TerminalConfirmMaxFrame = 16 << 10
)

// clip shortens s to at most n bytes on a rune boundary, marking the cut.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n - len("…")
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

type terminalConfirmFrame struct {
	ID string `json:"id"`
	*TerminalConfirm
	// Settled closes the dialog for ID: answered, or the wait was abandoned.
	Settled bool `json:"settled,omitempty"`
}

// Confirm asks the user through a dialog in the terminal panel and reports
// whether they confirmed. Keystrokes cannot answer it: the answer is a control
// frame carrying the prompt's random id, which only the panel sees, so a pasted
// script or keys typed ahead never confirm a command. With a Phrase, the typed
// phrase is checked here too. It returns false with the context's error when
// ctx or the client ends first.
//
// Use it only on a stream whose terminal panel declares TerminalConfig.Confirm;
// any other panel ignores the request and Confirm waits until ctx ends.
func (b *TerminalBridge) Confirm(ctx context.Context, req TerminalConfirm) (bool, error) {
	if len(req.Phrase) > maxConfirmPhrase {
		return false, fmt.Errorf("%w: confirmation phrase over %d bytes", ErrInvalidInput, maxConfirmPhrase)
	}
	req.Title = clip(req.Title, maxConfirmTitle)
	req.Button = clip(req.Button, maxConfirmTitle)
	req.Message = clip(req.Message, maxConfirmText)
	req.Command = clip(req.Command, maxConfirmText)
	id, err := confirmID()
	if err != nil {
		return false, err
	}
	answers := b.confirms.add(id)
	defer b.confirms.remove(id)
	out := b.Output()
	if err := writeConfirmFrame(out, terminalConfirmFrame{ID: id, TerminalConfirm: &req}); err != nil {
		return false, err
	}
	// The settle frame closes the dialog however the wait ends, and keeps a
	// replayed buffer from reopening a prompt that was already answered.
	defer func() { _ = writeConfirmFrame(out, terminalConfirmFrame{ID: id, Settled: true}) }()
	select {
	case msg := <-answers:
		if !msg.OK {
			return false, nil
		}
		return req.Phrase == "" || canonicalPhrase(msg.Phrase) == canonicalPhrase(req.Phrase), nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-b.client.Context().Done():
		return false, b.client.Context().Err()
	}
}

func writeConfirmFrame(w io.Writer, frame terminalConfirmFrame) error {
	payload, err := json.Marshal(frame)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "\x1b]%d;%s\x07", TerminalConfirmOSC, base64.StdEncoding.EncodeToString(payload))
	return err
}

func confirmID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

// canonicalPhrase compares a typed confirmation the way the confirm dialog
// does: trimmed and NFC-normalized, otherwise exact.
func canonicalPhrase(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}

// confirmWaiters routes confirmation answers to the Confirm call waiting on
// their id; an answer for no pending prompt is dropped.
type confirmWaiters struct {
	mu      sync.Mutex
	pending map[string]chan TerminalControl
}

func (w *confirmWaiters) add(id string) <-chan TerminalControl {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.pending == nil {
		w.pending = map[string]chan TerminalControl{}
	}
	ch := make(chan TerminalControl, 1)
	w.pending[id] = ch
	return ch
}

func (w *confirmWaiters) remove(id string) {
	w.mu.Lock()
	delete(w.pending, id)
	w.mu.Unlock()
}

func (w *confirmWaiters) answer(msg TerminalControl) {
	w.mu.Lock()
	ch, ok := w.pending[msg.ID]
	delete(w.pending, msg.ID)
	w.mu.Unlock()
	if ok {
		ch <- msg
	}
}
