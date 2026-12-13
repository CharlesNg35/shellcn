package rdp

import (
	"unicode/utf16"

	"github.com/x90skysn3k/grdp/protocol/pdu"
)

const wheelStep = 0x78

// inputSender abstracts the RDP input PDU writer so the bridge is testable.
type inputSender interface {
	send(kind uint16, events ...pdu.InputEventsInterface)
}

// bridge translates the browser's RFB input into RDP input events. Its methods
// are only called from the framebuffer server's single read loop, so the
// button-mask state needs no locking.
type bridge struct {
	out       inputSender
	prevMask  uint8
	modifiers map[scancode]bool
}

// ScancodeEvent receives the physical key noVNC reports through the QEMU
// extended key event: an XT scancode with bit 7 marking the 0xE0 prefix.
func (b *bridge) ScancodeEvent(down bool, keysym, keycode uint32) {
	if keycode == 0 || keycode > 0xff {
		b.KeyEvent(down, keysym)
		return
	}
	b.sendScancode(down, scancode{code: uint16(keycode & 0x7f), extended: keycode&0x80 != 0})
}

// KeyEvent handles a key the browser reported only as a keysym. Printable
// characters are typed as Unicode so they come out right on any remote
// layout; while Ctrl, Alt or Windows is held they go as US scancodes instead,
// because shortcuts address physical keys.
func (b *bridge) KeyEvent(down bool, keysym uint32) {
	key, mapped := keysymToScancode[keysym]
	if r, ok := keysymRune(keysym); ok && r != ' ' && (!mapped || !b.shortcutHeld()) {
		b.sendUnicode(down, r)
		return
	}
	if mapped {
		b.sendScancode(down, key)
	}
}

var shortcutModifiers = map[scancode]bool{
	sc(0x1d): true, ext(0x1d): true, // Ctrl
	sc(0x38):  true,                  // left Alt; right Alt is AltGr on many layouts
	ext(0x5b): true, ext(0x5c): true, // Windows
}

func (b *bridge) shortcutHeld() bool {
	for key, held := range b.modifiers {
		if held && shortcutModifiers[key] {
			return true
		}
	}
	return false
}

func (b *bridge) sendScancode(down bool, key scancode) {
	if shortcutModifiers[key] {
		if b.modifiers == nil {
			b.modifiers = map[scancode]bool{}
		}
		b.modifiers[key] = down
	}
	ev := &pdu.ScancodeKeyEvent{KeyCode: key.code}
	if key.extended {
		ev.KeyboardFlags |= pdu.KBDFLAGS_EXTENDED
	}
	if !down {
		ev.KeyboardFlags |= pdu.KBDFLAGS_RELEASE
	}
	b.out.send(pdu.INPUT_EVENT_SCANCODE, ev)
}

func (b *bridge) sendUnicode(down bool, r rune) {
	var flags uint16
	if !down {
		flags = pdu.KBDFLAGS_RELEASE
	}
	units := utf16.Encode([]rune{r})
	events := make([]pdu.InputEventsInterface, 0, len(units))
	for _, u := range units {
		events = append(events, &pdu.UnicodeKeyEvent{KeyboardFlags: flags, Unicode: u})
	}
	b.out.send(pdu.INPUT_EVENT_UNICODE, events...)
}

// TypeText types text as Unicode key presses, for pasting into sessions that
// have no clipboard channel.
func (b *bridge) TypeText(text string) {
	for _, r := range text {
		if r == '\n' {
			b.sendScancode(true, sc(0x1c))
			b.sendScancode(false, sc(0x1c))
			continue
		}
		if r == '\r' {
			continue
		}
		b.sendUnicode(true, r)
		b.sendUnicode(false, r)
	}
}

var pointerButtons = [...]struct {
	mask uint8
	flag uint16
}{
	{0x1, pdu.PTRFLAGS_BUTTON1}, // left
	{0x2, pdu.PTRFLAGS_BUTTON3}, // middle
	{0x4, pdu.PTRFLAGS_BUTTON2}, // right
}

var wheelButtons = [...]struct {
	mask uint8
	flag uint16
}{
	{0x08, pdu.PTRFLAGS_WHEEL | wheelStep},                                          // up
	{0x10, pdu.PTRFLAGS_WHEEL | pdu.PTRFLAGS_WHEEL_NEGATIVE | (0x100 - wheelStep)},  // down
	{0x20, pdu.PTRFLAGS_HWHEEL | pdu.PTRFLAGS_WHEEL_NEGATIVE | (0x100 - wheelStep)}, // left
	{0x40, pdu.PTRFLAGS_HWHEEL | wheelStep},                                         // right
}

// PointerEvent sends the move, then one event per button edge. RFB reports a
// wheel notch as a press and release of buttons 4-7; only the press scrolls.
func (b *bridge) PointerEvent(mask uint8, x, y int) {
	pos := func(flags uint16) *pdu.PointerEvent {
		return &pdu.PointerEvent{PointerFlags: flags, XPos: uint16(x), YPos: uint16(y)}
	}
	events := []pdu.InputEventsInterface{pos(pdu.PTRFLAGS_MOVE)}
	for _, btn := range pointerButtons {
		was, now := b.prevMask&btn.mask != 0, mask&btn.mask != 0
		switch {
		case now && !was:
			events = append(events, pos(btn.flag|pdu.PTRFLAGS_DOWN))
		case !now && was:
			events = append(events, pos(btn.flag))
		}
	}
	for _, w := range wheelButtons {
		if mask&w.mask != 0 && b.prevMask&w.mask == 0 {
			events = append(events, pos(w.flag))
		}
	}
	b.prevMask = mask
	b.out.send(pdu.INPUT_EVENT_MOUSE, events...)
}
