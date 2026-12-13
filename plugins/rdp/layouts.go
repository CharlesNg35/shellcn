package rdp

import (
	"github.com/x90skysn3k/grdp/protocol/sec"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// keyboardLayout is a remote keyboard layout the RDP server is told the client
// uses (its Windows input locale id). The server maps physical keys with it.
type keyboardLayout struct {
	value string
	label string
	id    uint32
}

var keyboardLayouts = []keyboardLayout{
	{keyboardUS, "English (US)", 0x0409},
	{"en-gb", "English (UK)", 0x0809},
	{"de-de", "German", 0x0407},
	{"de-ch", "German (Switzerland)", 0x0807},
	{"fr-fr", "French", 0x040c},
	{"fr-be", "French (Belgium)", 0x080c},
	{"fr-ch", "French (Switzerland)", 0x100c},
	{"es-es", "Spanish", 0x040a},
	{"it-it", "Italian", 0x0410},
	{"pt-pt", "Portuguese", 0x0816},
	{"pt-br", "Portuguese (Brazil)", 0x0416},
	{"nl-nl", "Dutch", 0x0413},
	{"da-dk", "Danish", 0x0406},
	{"nb-no", "Norwegian", 0x0414},
	{"sv-se", "Swedish", 0x041d},
	{"fi-fi", "Finnish", 0x040b},
	{keyboardUnicode, "Other (English US, type characters as Unicode)", 0x0409},
}

func keyboardOptions() []plugin.Option {
	out := make([]plugin.Option, len(keyboardLayouts))
	for i, l := range keyboardLayouts {
		out[i] = plugin.Option{Label: l.label, Value: l.value}
	}
	return out
}

// lookupKeyboard returns the layout id for a configured value and whether
// typed text goes as Unicode: on any layout but US, US-position scancodes
// would type the wrong characters.
func lookupKeyboard(value string) (id uint32, unicode bool) {
	for _, l := range keyboardLayouts {
		if l.value == value {
			return l.id, l.value != keyboardUS
		}
	}
	return 0x0409, false
}

// Connection speed presets, as in Microsoft's client: the slower the link,
// the more desktop effects the server is asked to leave out.
const (
	fieldSpeed     = "connection_speed"
	speedLAN       = "lan"
	speedBroadband = "broadband"
	speedLow       = "low"
)

func speedOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "LAN (all effects, font smoothing)", Value: speedLAN},
		{Label: "Broadband (no wallpaper)", Value: speedBroadband},
		{Label: "Low bandwidth (no wallpaper, themes or animations)", Value: speedLow},
	}
}

func performanceFlags(speed string) uint32 {
	switch speed {
	case speedLAN:
		return sec.PERF_ENABLE_FONT_SMOOTHING | sec.PERF_ENABLE_DESKTOP_COMPOSITION
	case speedLow:
		return sec.PERF_DISABLE_WALLPAPER | sec.PERF_DISABLE_FULLWINDOWDRAG | sec.PERF_DISABLE_MENUANIMATIONS |
			sec.PERF_DISABLE_THEMING | sec.PERF_DISABLE_CURSOR_SHADOW | sec.PERF_DISABLE_CURSORSETTINGS
	default:
		return sec.PERF_DISABLE_WALLPAPER | sec.PERF_ENABLE_FONT_SMOOTHING
	}
}
