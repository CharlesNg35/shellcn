package plugin

import (
	"errors"
	"slices"
	"testing"
	"time"
)

func TestConnectConfigReaders(t *testing.T) {
	cfg := ConnectConfig{Config: map[string]any{
		"name": "  primary ", "blank": "  ", "notstr": 3,
		"limit": float64(250), "huge": float64(9000), "zero": float64(0), "neg": -4, "text": "12",
		"timeout": "45s", "secs": float64(15), "fraction": 1.5, "badd": "soon", "negd": "-3s",
		"hosts":    "a:1, b:2\n\n c:3\t",
		"enormous": 1e19, "tiny": -1e19, "overflow": 1e12, "longstr": "99999999h", "year": "9000h",
		"subns": 1e-10, "subnstext": "1e-10", "hugetext": " 9000 ",
	}}
	if got := cfg.StringOr("name", "x"); got != "primary" {
		t.Errorf("StringOr trims: %q", got)
	}
	for _, key := range []string{"blank", "notstr", "missing"} {
		if got := cfg.StringOr(key, "def"); got != "def" {
			t.Errorf("StringOr(%s) = %q, want def", key, got)
		}
	}
	ints := map[string]int{
		"limit": 250, "huge": 500, "zero": 50, "neg": 50, "enormous": 500, "tiny": 50,
		"fraction": 1, "text": 12, "hugetext": 500, "missing": 50, "name": 50, "timeout": 50,
	}
	for key, want := range ints {
		if got := cfg.IntIn(key, 50, 1, 500); got != want {
			t.Errorf("IntIn(%s) = %d, want %d", key, got, want)
		}
	}
	durations := map[string]time.Duration{
		"timeout": 45 * time.Second, "secs": 15 * time.Second, "fraction": 1500 * time.Millisecond,
		"text": 12 * time.Second, "overflow": MaxConfigDuration, "year": MaxConfigDuration,
		"badd": time.Minute, "negd": time.Minute, "zero": time.Minute, "neg": time.Minute,
		"tiny": time.Minute, "longstr": time.Minute, "missing": time.Minute,
		"subns": time.Nanosecond, "subnstext": time.Nanosecond,
	}
	for key, want := range durations {
		if got := cfg.Duration(key, time.Minute); got != want {
			t.Errorf("Duration(%s) = %v, want %v", key, got, want)
		}
	}
	if got := cfg.List("hosts"); !slices.Equal(got, []string{"a:1", "b:2", "c:3"}) {
		t.Errorf("List = %q", got)
	}
	if got := cfg.List("missing"); len(got) != 0 {
		t.Errorf("List of a missing key = %q", got)
	}
}

func TestParseOptionalDuration(t *testing.T) {
	for raw, want := range map[string]time.Duration{"": 0, " 0 ": 0, "90s": 90 * time.Second} {
		if got, err := ParseOptionalDuration(raw, "retention"); err != nil || got != want {
			t.Errorf("ParseOptionalDuration(%q) = %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"soon", "-1m"} {
		if _, err := ParseOptionalDuration(raw, "retention"); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ParseOptionalDuration(%q) = %v, want invalid input", raw, err)
		}
	}
}

func TestIntInReadsZeroAsSetWhenTheRangeAllowsIt(t *testing.T) {
	cfg := ConnectConfig{Config: map[string]any{"zero": 0, "neg": -3}}
	if got := cfg.IntIn("zero", 5, 0, 10); got != 0 {
		t.Errorf("IntIn(zero, low 0) = %d, want 0", got)
	}
	if got := cfg.IntIn("neg", 5, -10, 10); got != -3 {
		t.Errorf("IntIn(neg, low -10) = %d, want -3", got)
	}
}
