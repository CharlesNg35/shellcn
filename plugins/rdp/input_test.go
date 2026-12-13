package rdp

import (
	"reflect"
	"testing"

	"github.com/x90skysn3k/grdp/protocol/pdu"
)

type sentEvent struct {
	kind  uint16
	flags uint16
	code  uint16
}

type fakeSender struct{ events []sentEvent }

func (f *fakeSender) send(kind uint16, events ...pdu.InputEventsInterface) {
	for _, e := range events {
		switch ev := e.(type) {
		case *pdu.ScancodeKeyEvent:
			f.events = append(f.events, sentEvent{kind, ev.KeyboardFlags, ev.KeyCode})
		case *pdu.UnicodeKeyEvent:
			f.events = append(f.events, sentEvent{kind, ev.KeyboardFlags, ev.Unicode})
		case *pdu.PointerEvent:
			f.events = append(f.events, sentEvent{kind, ev.PointerFlags, 0})
		case *pdu.SynchronizeEvent:
			f.events = append(f.events, sentEvent{kind, 0, 0})
		}
	}
}

func TestKeysymFallbackSendsExtendedAndUnicodeKeys(t *testing.T) {
	scan := func(flags, code uint16) sentEvent { return sentEvent{pdu.INPUT_EVENT_SCANCODE, flags, code} }
	uni := func(flags, code uint16) sentEvent { return sentEvent{pdu.INPUT_EVENT_UNICODE, flags, code} }
	cases := []struct {
		name   string
		keysym uint32
		down   bool
		want   []sentEvent
	}{
		{"letter is typed as unicode", 0x61, true, []sentEvent{uni(0, 'a')}},
		{"capital letter keeps its case", 0x41, false, []sentEvent{uni(pdu.KBDFLAGS_RELEASE, 'A')}},
		{"space stays a key", 0x20, true, []sentEvent{scan(0, 0x39)}},
		{"delete", 0xffff, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x53)}},
		{"home", 0xff50, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x47)}},
		{"end", 0xff57, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x4f)}},
		{"page up", 0xff55, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x49)}},
		{"page down", 0xff56, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x51)}},
		{"insert", 0xff63, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x52)}},
		{"arrow up is extended", 0xff52, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x48)}},
		{"windows key", 0xffeb, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x5b)}},
		{"altgr", 0xfe03, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x38)}},
		{"numpad 7", 0xffb7, true, []sentEvent{scan(0, 0x47)}},
		{"numpad enter", 0xff8d, true, []sentEvent{scan(pdu.KBDFLAGS_EXTENDED, 0x1c)}},
		{"latin-1 e acute", 0xe9, true, []sentEvent{uni(0, 0xe9)}},
		{"euro sign", 0x010020ac, false, []sentEvent{uni(pdu.KBDFLAGS_RELEASE, 0x20ac)}},
		{"astral emoji uses surrogates", 0x0101f600, true, []sentEvent{uni(0, 0xd83d), uni(0, 0xde00)}},
		{"unknown keysym is dropped", 0xfd01, true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := &fakeSender{}
			(&bridge{out: out, unicodeText: true}).KeyEvent(tc.down, tc.keysym)
			if !reflect.DeepEqual(out.events, tc.want) {
				t.Fatalf("events = %+v, want %+v", out.events, tc.want)
			}
		})
	}
}

func TestShortcutsUsePhysicalKeys(t *testing.T) {
	out := &fakeSender{}
	b := &bridge{out: out}
	b.KeyEvent(true, 0xffe3) // Control_L
	b.KeyEvent(true, 0x63)   // c
	b.KeyEvent(false, 0x63)
	b.KeyEvent(false, 0xffe3)
	b.KeyEvent(true, 0x63) // c again, no modifier held
	want := []sentEvent{
		{pdu.INPUT_EVENT_SCANCODE, 0, 0x1d},
		{pdu.INPUT_EVENT_SCANCODE, 0, 0x2e},
		{pdu.INPUT_EVENT_SCANCODE, pdu.KBDFLAGS_RELEASE, 0x2e},
		{pdu.INPUT_EVENT_SCANCODE, pdu.KBDFLAGS_RELEASE, 0x1d},
		{pdu.INPUT_EVENT_SCANCODE, 0, 0x2e},
	}
	if !reflect.DeepEqual(out.events, want) {
		t.Fatalf("events = %+v, want %+v", out.events, want)
	}
}

func TestScancodeEventUsesPhysicalKey(t *testing.T) {
	out := &fakeSender{}
	b := &bridge{out: out}
	b.ScancodeEvent(true, 0xff52, 0xc8)  // ArrowUp: 0xE0 0x48
	b.ScancodeEvent(false, 0x71, 0x10)   // 'q' on the physical Q key (AZERTY 'a')
	b.ScancodeEvent(true, 0x010020ac, 0) // no physical key: falls back to keysym
	want := []sentEvent{
		{pdu.INPUT_EVENT_SCANCODE, pdu.KBDFLAGS_EXTENDED, 0x48},
		{pdu.INPUT_EVENT_SCANCODE, pdu.KBDFLAGS_RELEASE, 0x10},
		{pdu.INPUT_EVENT_UNICODE, 0, 0x20ac},
	}
	if !reflect.DeepEqual(out.events, want) {
		t.Fatalf("events = %+v, want %+v", out.events, want)
	}
}

func TestPointerWheelSendsSignedRotation(t *testing.T) {
	move := sentEvent{pdu.INPUT_EVENT_MOUSE, pdu.PTRFLAGS_MOVE, 0}
	mouse := func(flags uint16) sentEvent { return sentEvent{pdu.INPUT_EVENT_MOUSE, flags, 0} }
	cases := []struct {
		name string
		mask uint8
		want []sentEvent
	}{
		{"wheel up", 0x08, []sentEvent{move, mouse(pdu.PTRFLAGS_WHEEL | 0x78)}},
		{"wheel down", 0x10, []sentEvent{move, mouse(pdu.PTRFLAGS_WHEEL | pdu.PTRFLAGS_WHEEL_NEGATIVE | 0x88)}},
		{"wheel left", 0x20, []sentEvent{move, mouse(pdu.PTRFLAGS_HWHEEL | pdu.PTRFLAGS_WHEEL_NEGATIVE | 0x88)}},
		{"wheel right", 0x40, []sentEvent{move, mouse(pdu.PTRFLAGS_HWHEEL | 0x78)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := &fakeSender{}
			b := &bridge{out: out}
			b.PointerEvent(tc.mask, 10, 20)
			b.PointerEvent(0, 10, 20) // noVNC releases the wheel button right away
			if want := append(tc.want, move); !reflect.DeepEqual(out.events, want) {
				t.Fatalf("events = %+v, want %+v", out.events, want)
			}
		})
	}
}

func TestPointerButtonsSendEdgesOnly(t *testing.T) {
	out := &fakeSender{}
	b := &bridge{out: out}
	b.PointerEvent(0x1, 1, 1) // left down
	b.PointerEvent(0x1, 2, 2) // drag: move only
	b.PointerEvent(0x5, 2, 2) // right down while left held
	b.PointerEvent(0x0, 2, 2) // both up
	var got []uint16
	for _, e := range out.events {
		if e.flags != pdu.PTRFLAGS_MOVE {
			got = append(got, e.flags)
		}
	}
	want := []uint16{
		pdu.PTRFLAGS_BUTTON1 | pdu.PTRFLAGS_DOWN,
		pdu.PTRFLAGS_BUTTON2 | pdu.PTRFLAGS_DOWN,
		pdu.PTRFLAGS_BUTTON1,
		pdu.PTRFLAGS_BUTTON2,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("button flags = %#x, want %#x", got, want)
	}
}

func TestTypedTextUsesUSScancodesWithShift(t *testing.T) {
	scan := func(flags, code uint16) sentEvent { return sentEvent{pdu.INPUT_EVENT_SCANCODE, flags, code} }
	up := uint16(pdu.KBDFLAGS_RELEASE)
	out := &fakeSender{}
	b := &bridge{out: out}
	for _, keysym := range []uint32{0x41, 0x7e, 0x61, 0xe9} { // A ~ a é
		b.KeyEvent(true, keysym)
		b.KeyEvent(false, keysym)
	}
	want := []sentEvent{
		scan(0, 0x2a), scan(0, 0x1e), scan(up, 0x1e), scan(up, 0x2a),
		scan(0, 0x2a), scan(0, 0x29), scan(up, 0x29), scan(up, 0x2a),
		scan(0, 0x1e), scan(up, 0x1e),
		{pdu.INPUT_EVENT_UNICODE, 0, 0xe9},
		{pdu.INPUT_EVENT_UNICODE, up, 0xe9},
	}
	if !reflect.DeepEqual(out.events, want) {
		t.Fatalf("events = %+v, want %+v", out.events, want)
	}
}

func TestTypedCapitalWhileShiftIsHeldAddsNoShift(t *testing.T) {
	out := &fakeSender{}
	b := &bridge{out: out}
	b.ScancodeEvent(true, 0xffe1, 0x2a)
	b.KeyEvent(true, 0x41)
	want := []sentEvent{{pdu.INPUT_EVENT_SCANCODE, 0, 0x2a}, {pdu.INPUT_EVENT_SCANCODE, 0, 0x1e}}
	if !reflect.DeepEqual(out.events, want) {
		t.Fatalf("events = %+v, want %+v", out.events, want)
	}
}

func TestResetKeyboardSyncsAndReleasesModifiers(t *testing.T) {
	out := &fakeSender{}
	resetKeyboard(out, 0)
	if out.events[0] != (sentEvent{pdu.INPUT_EVENT_SYNC, 0, 0}) {
		t.Fatalf("first event = %+v, want a synchronize event", out.events[0])
	}
	released := map[uint16]int{}
	for _, ev := range out.events[1:] {
		if ev.kind != pdu.INPUT_EVENT_SCANCODE || ev.flags&pdu.KBDFLAGS_RELEASE == 0 {
			t.Fatalf("unexpected event %+v", ev)
		}
		released[ev.code]++
	}
	for _, code := range []uint16{0x1d, 0x38, 0x2a, 0x36, 0x5b, 0x5c} {
		if released[code] == 0 {
			t.Errorf("modifier %#x not released", code)
		}
	}
}
