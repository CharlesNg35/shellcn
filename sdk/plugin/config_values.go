package plugin

import (
	"fmt"
	"math"
	"strconv"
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

// IntIn returns the number at key clamped to [low, high], or def when it is
// absent or not a number. A fraction is truncated. Both bounds are required;
// pick a real ceiling for counts such as pool sizes.
func (c ConnectConfig) IntIn(key string, def, low, high int) int {
	n, ok := numberValue(c.Config[key])
	if !ok || math.IsNaN(n) {
		return def
	}
	return int(max(float64(low), min(float64(high), math.Trunc(n))))
}

// MaxConfigDuration is the longest duration Duration returns; a longer value
// is clamped to it.
const MaxConfigDuration = 365 * 24 * time.Hour

// Duration reads a Go duration ("30s", "5m") or a number of seconds (10 or
// "10") at key, clamped to MaxConfigDuration. It returns def when the value is
// absent, unreadable (including a duration string too large to represent), or
// not positive, so it never returns a negative or zero duration.
func (c ConnectConfig) Duration(key string, def time.Duration) time.Duration {
	var seconds float64
	switch v := c.Config[key].(type) {
	case string:
		raw := strings.TrimSpace(v)
		if d, err := time.ParseDuration(raw); err == nil {
			seconds = d.Seconds()
		} else if n, err := strconv.ParseFloat(raw, 64); err == nil {
			seconds = n
		}
	default:
		seconds, _ = numberValue(v)
	}
	if math.IsNaN(seconds) || seconds <= 0 {
		return def
	}
	if seconds >= MaxConfigDuration.Seconds() {
		return MaxConfigDuration
	}
	return time.Duration(seconds * float64(time.Second))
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
