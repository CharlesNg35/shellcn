package rdp

import (
	"errors"
	"strings"
	"testing"

	"github.com/x90skysn3k/grdp/protocol/sec"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestParseConnectOptionsRejectsURLHostAndUnknownAuth(t *testing.T) {
	base := map[string]any{"host": "https://rdp.example", "username": "u", "password": "p"}
	if _, err := parseConnectOptions(plugin.ConnectConfig{Config: base}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("URL host should fail as invalid input, got %v", err)
	}
	base["host"] = "rdp.example"
	base["auth"] = "kerberos"
	if _, err := parseConnectOptions(plugin.ConnectConfig{Config: base}); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("unknown auth should fail as invalid input, got %v", err)
	}
}

func TestParseConnectOptionsRequiresPasswordMaterial(t *testing.T) {
	_, err := parseConnectOptions(plugin.ConnectConfig{Config: map[string]any{
		"host": "rdp.example", "username": "u", "password": "",
	}})
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("missing password should fail as invalid input, got %v", err)
	}
}

func TestManifestUsesDesktopSizeSelect(t *testing.T) {
	var found bool
	values := map[any]bool{}
	for _, group := range New().Manifest().Config.Groups {
		for _, field := range group.Fields {
			if field.Key != "resolution" {
				continue
			}
			found = true
			if field.Label != "Desktop size" || field.Type != plugin.FieldSelect {
				t.Fatalf("resolution field = %#v", field)
			}
			if len(field.Options) < 4 {
				t.Fatalf("resolution should provide common desktop sizes: %#v", field.Options)
			}
			for _, option := range field.Options {
				values[option.Value] = true
			}
		}
	}
	if !found {
		t.Fatal("missing resolution field")
	}
	for _, want := range []string{"1920x1080", "2560x1440", "3840x2160"} {
		if !values[want] {
			t.Fatalf("resolution options missing %s: %#v", want, values)
		}
	}
}

func TestSessionSettingsParse(t *testing.T) {
	base := func(extra map[string]any) map[string]any {
		m := map[string]any{"host": "rdp.example", "username": "u", "password": "p"}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	cases := []struct {
		name     string
		cfg      map[string]any
		keyboard uint32
		unicode  bool
		perf     uint32
	}{
		{"defaults", base(nil), 0x0409, false, performanceFlags(speedBroadband)},
		{"french on a slow link", base(map[string]any{fieldKeyboard: "fr-fr", fieldSpeed: speedLow}), 0x040c, true, performanceFlags(speedLow)},
		{"older unicode choice", base(map[string]any{fieldKeyboard: keyboardUnicode}), 0x0409, true, performanceFlags(speedBroadband)},
		{"unknown layout falls back to US", base(map[string]any{fieldKeyboard: "xx"}), 0x0409, false, performanceFlags(speedBroadband)},
	}
	for _, tc := range cases {
		opts, err := parseConnectOptions(plugin.ConnectConfig{Config: tc.cfg})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if opts.Keyboard != tc.keyboard || opts.Unicode != tc.unicode || opts.Perf != tc.perf {
			t.Fatalf("%s: keyboard %#x unicode %v perf %#x", tc.name, opts.Keyboard, opts.Unicode, opts.Perf)
		}
	}
	if performanceFlags(speedLow)&sec.PERF_DISABLE_THEMING == 0 || performanceFlags(speedLAN)&sec.PERF_DISABLE_WALLPAPER != 0 {
		t.Fatal("speed presets do not match their labels")
	}
}

func TestStartProgramIsLimitedToWhatRDPCarries(t *testing.T) {
	schema := configSchema("rdp")
	values := func(program, folder string) map[string]any {
		return map[string]any{
			"host": "rdp.example", "port": 3389, "auth": "password", "username": "u", "password": "p",
			fieldTLSMode: tlsModeInsecure, fieldStartProgram: program, fieldStartFolder: folder,
		}
	}
	if err := schema.ValidateValues(values(strings.Repeat("a", 255), strings.Repeat("b", 255)), nil); err != nil {
		t.Fatalf("255 characters is allowed: %v", err)
	}
	for _, tc := range []map[string]any{values(strings.Repeat("a", 256), ""), values("app.exe", strings.Repeat("b", 256))} {
		err := schema.ValidateValues(tc, nil)
		if !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("256 characters should be refused, got %v", err)
		}
	}
}
