package plugin

import (
	"fmt"
	"strings"
	"time"
)

// StringOr returns the trimmed string at key, or def when it is absent, not a
// string, or blank.
func (c ConnectConfig) StringOr(key, def string) string {
	if s := strings.TrimSpace(c.String(key)); s != "" {
		return s
	}
	return def
}

// IntIn returns the number at key capped at high (no cap when high <= 0), or
// def when it is absent, not a number, or below low.
func (c ConnectConfig) IntIn(key string, def, low, high int) int {
	n, ok := numberValue(c.Config[key])
	if !ok || int(n) < low {
		return def
	}
	if high > 0 && int(n) > high {
		return high
	}
	return int(n)
}

// Duration reads a Go duration ("30s", "5m") or a bare number of seconds at
// key; def when it is absent, does not parse, or is not positive.
func (c ConnectConfig) Duration(key string, def time.Duration) time.Duration {
	switch v := c.Config[key].(type) {
	case string:
		if d, err := time.ParseDuration(strings.TrimSpace(v)); err == nil && d > 0 {
			return d
		}
	default:
		if n, ok := numberValue(v); ok && n > 0 {
			return time.Duration(n * float64(time.Second))
		}
	}
	return def
}

// List splits the string at key into its entries (see SplitList).
func (c ConnectConfig) List(key string) []string { return SplitList(c.String(key)) }

// SplitList splits a comma-, tab- or line-separated value into its trimmed,
// non-blank entries.
func SplitList(raw string) []string {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '\n' || r == '\r' || r == '\t'
	})
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ParseOptionalDuration parses a non-negative Go duration where blank or "0"
// means none; label names the value in the invalid-input error.
func ParseOptionalDuration(raw, label string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "0" {
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("%w: %s must be a duration such as 30s or 5m", ErrInvalidInput, label)
	}
	if d < 0 {
		return 0, fmt.Errorf("%w: %s cannot be negative", ErrInvalidInput, label)
	}
	return d, nil
}
