package rdp

import (
	"strings"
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
// button-mask and held-key state need no locking.
type bridge struct {
	out      inputSender
	prevMask uint8
	held     map[scancode]bool
	// unicodeText types characters as Unicode input instead of US-layout
	// scancodes, for remote machines with another keyboard layout.
	unicodeText bool
	// typedShift is the Shift press added for a typed character.
	typedShift bool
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

// KeyEvent handles a key the browser reported only as a keysym, such as text
// typed from the toolbar. ASCII characters are typed as US-layout scancodes
// (with Shift when the character needs it), which every RDP server accepts;
// other characters, or every character when unicodeText is set, go as
// Unicode input. While Ctrl, Alt or Windows is held, mapped keys go as
// scancodes because shortcuts address physical keys.
func (b *bridge) KeyEvent(down bool, keysym uint32) {
	key, mapped := keysymToScancode[keysym]
	r, printable := keysymRune(keysym)
	switch {
	case !printable || r == ' ' || (mapped && b.shortcutHeld()):
		if mapped {
			b.sendScancode(down, key)
		}
	case mapped && r < 0x80 && !b.unicodeText:
		b.sendTyped(down, key, shiftedASCII(r))
	default:
		b.sendUnicode(down, r)
	}
}

var (
	leftShift  = sc(0x2a)
	rightShift = sc(0x36)

	shortcutModifiers = map[scancode]bool{
		sc(0x1d): true, ext(0x1d): true, // Ctrl
		sc(0x38):  true,                  // left Alt; right Alt is AltGr on many layouts
		ext(0x5b): true, ext(0x5c): true, // Windows
	}
	// modifierKeys are released when a session starts or ends, so a key held
	// when a previous session dropped cannot stay down on the remote.
	modifierKeys = []scancode{
		sc(0x1d), ext(0x1d), sc(0x38), ext(0x38), ext(0x5b), ext(0x5c), leftShift, rightShift,
	}
)

func isModifier(key scancode) bool {
	return shortcutModifiers[key] || key == ext(0x38) || key == leftShift || key == rightShift
}

func (b *bridge) shortcutHeld() bool {
	for key, held := range b.held {
		if held && shortcutModifiers[key] {
			return true
		}
	}
	return false
}

// shiftedASCII reports whether a US keyboard needs Shift for r.
func shiftedASCII(r rune) bool {
	return (r >= 'A' && r <= 'Z') || strings.ContainsRune(`~!@#$%^&*()_+{}|:"<>?`, r)
}

func (b *bridge) sendTyped(down bool, key scancode, shift bool) {
	if !down {
		b.sendScancode(false, key)
		if b.typedShift {
			b.typedShift = false
			b.sendScancode(false, leftShift)
		}
		return
	}
	if shift && !b.held[leftShift] && !b.held[rightShift] {
		b.typedShift = true
		b.sendScancode(true, leftShift)
	}
	b.sendScancode(true, key)
}

func (b *bridge) sendScancode(down bool, key scancode) {
	if isModifier(key) {
		if b.held == nil {
			b.held = map[scancode]bool{}
		}
		b.held[key] = down
	}
	b.out.send(pdu.INPUT_EVENT_SCANCODE, keyEvent(down, key))
}

func keyEvent(down bool, key scancode) *pdu.ScancodeKeyEvent {
	ev := &pdu.ScancodeKeyEvent{KeyCode: key.code}
	if key.extended {
		ev.KeyboardFlags |= pdu.KBDFLAGS_EXTENDED
	}
	if !down {
		ev.KeyboardFlags |= pdu.KBDFLAGS_RELEASE
	}
	return ev
}

// Synchronize event toggle flags (TS_SYNC_*_LOCK).
const (
	syncScrollLock uint32 = 1 << iota
	syncNumLock
	syncCapsLock
)

// lockFlag reports the lock a key press toggles.
func lockFlag(ev *pdu.ScancodeKeyEvent) uint32 {
	if ev.KeyboardFlags&(pdu.KBDFLAGS_RELEASE|pdu.KBDFLAGS_EXTENDED) != 0 {
		return 0
	}
	switch ev.KeyCode {
	case 0x3a:
		return syncCapsLock
	case 0x45:
		return syncNumLock
	case 0x46:
		return syncScrollLock
	}
	return 0
}

// resetKeyboard synchronizes the lock keys to locks and releases every
// modifier, so the remote starts from a known keyboard state.
func resetKeyboard(out inputSender, locks uint32) {
	out.send(pdu.INPUT_EVENT_SYNC, &pdu.SynchronizeEvent{ToggleFlags: locks})
	events := make([]pdu.InputEventsInterface, 0, len(modifierKeys))
	for _, key := range modifierKeys {
		events = append(events, keyEvent(false, key))
	}
	out.send(pdu.INPUT_EVENT_SCANCODE, events...)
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
