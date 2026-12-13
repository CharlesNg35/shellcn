package plugin

import (
	"bytes"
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
// whether they confirmed. Keystrokes cannot confirm it: a confirm is a control
// frame carrying the prompt's random id, which only the panel sees, so a pasted
// script or keys typed ahead never confirm a command. Ctrl+C or Ctrl+D cancels
// it, since a cancel is always safe. With a Phrase, the panel keeps the confirm
// button off until the phrase is typed; the answer must echo the prompt's
// phrase. A dialog too large for one frame is never sent and counts as a
// cancel. It returns false with the context's error when ctx or the client
// ends first.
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
	payload, ok := fitConfirmFrame(terminalConfirmFrame{ID: id, TerminalConfirm: &req})
	if !ok {
		return false, nil
	}
	answers := b.confirms.add(id)
	defer b.confirms.remove(id)
	out := b.Output()
	if err := writeOSC(out, payload); err != nil {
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
	payload, err := encodeConfirmFrame(frame)
	if err != nil {
		return err
	}
	return writeOSC(w, payload)
}

func writeOSC(w io.Writer, payload string) error {
	_, err := fmt.Fprintf(w, "\x1b]%d;%s\x07", TerminalConfirmOSC, payload)
	return err
}

// encodeConfirmFrame is the base64 JSON the panel decodes. HTML escaping is
// off: it would grow each <, > and & sixfold for no reason in a terminal.
func encodeConfirmFrame(frame terminalConfirmFrame) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(frame); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(bytes.TrimRight(buf.Bytes(), "\n")), nil
}

// fitConfirmFrame encodes the frame, halving the command and then the message
// until it fits under TerminalConfirmMaxFrame; false means it never did.
func fitConfirmFrame(frame terminalConfirmFrame) (string, bool) {
	req := *frame.TerminalConfirm
	frame.TerminalConfirm = &req
	for _, field := range []*string{&req.Command, &req.Message} {
		for {
			payload, err := encodeConfirmFrame(frame)
			if err != nil {
				return "", false
			}
			if len(payload) <= TerminalConfirmMaxFrame {
				return payload, true
			}
			if *field == "" {
				break
			}
			if len(*field) <= 2*len("…") {
				*field = ""
			} else {
				*field = clip(*field, len(*field)/2)
			}
		}
	}
	return "", false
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

// interrupt cancels every pending prompt when the frame holds Ctrl+C or
// Ctrl+D, and returns the frame without those keys so they don't also reach
// the program once it resumes. With no prompt pending the frame is unchanged.
func (w *confirmWaiters) interrupt(frame []byte) []byte {
	if !bytes.ContainsAny(frame, "\x03\x04") {
		return frame
	}
	w.mu.Lock()
	pending := w.pending
	w.pending = nil
	w.mu.Unlock()
	if len(pending) == 0 {
		return frame
	}
	for _, ch := range pending {
		ch <- TerminalControl{Type: TerminalControlConfirm}
	}
	kept := make([]byte, 0, len(frame))
	for _, c := range frame {
		if c != 0x03 && c != 0x04 {
			kept = append(kept, c)
		}
	}
	return kept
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
