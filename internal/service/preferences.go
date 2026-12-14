package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// MaxPreferenceKeyLen leaves room for the connection prefix of a stored key,
// since MySQL keeps a string primary key in 191 characters.
const MaxPreferenceKeyLen = 128

const MaxPreferenceBytes = 16 << 10

// MaxPreferencesPerUser caps the user's own keys and MaxPreferencesPerConnection
// each connection's keys, apart, so keys left on a connection the user can no
// longer reach never use up the user's own room.
const (
	MaxPreferencesPerUser       = 500
	MaxPreferencesPerConnection = 100
)

// A key is a lowercase namespace followed by up to six dot-separated parts,
// e.g. "dashboard.main" or "desktop.display".
var (
	preferenceKeyRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[A-Za-z0-9_:-]+){0,6}$`)
	preferencePrefixRe = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[A-Za-z0-9_:-]*){0,6}$`)
)

// PreferenceScope is whose preferences these are and, for values kept on one
// connection, which connection. A connection's values are deleted with it.
type PreferenceScope struct {
	UserID       string
	ConnectionID string
}

// storedKey keeps a connection's keys apart from the user's other keys; "@"
// and "/" never occur in a client key, so the two cannot collide.
func (sc PreferenceScope) storedKey(key string) string {
	if sc.ConnectionID == "" {
		return key
	}
	return "@" + sc.ConnectionID + "/" + key
}

func (sc PreferenceScope) clientKey(stored string) string {
	return strings.TrimPrefix(stored, sc.storedKey(""))
}

// Preference is one stored value as the API returns it. Values are kept in
// plain text: they are for UI choices, never for secrets.
type Preference struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func ValidPreferenceKey(key string) bool {
	return len(key) <= MaxPreferenceKeyLen && preferenceKeyRe.MatchString(key)
}

func invalidPreferenceKey() error {
	return fmt.Errorf("%w: preference key must be a lowercase namespace and dot-separated parts, at most %d characters", plugin.ErrInvalidInput, MaxPreferenceKeyLen)
}

func (sc PreferenceScope) toPreference(p models.Preference) Preference {
	return Preference{Key: sc.clientKey(p.Key), Value: json.RawMessage(p.Value), UpdatedAt: p.UpdatedAt}
}

func GetPreference(ctx context.Context, prefs store.PreferenceStore, sc PreferenceScope, key string) (Preference, error) {
	if !ValidPreferenceKey(key) {
		return Preference{}, invalidPreferenceKey()
	}
	p, err := prefs.Get(ctx, sc.UserID, sc.storedKey(key))
	if errors.Is(err, store.ErrNotFound) {
		return Preference{}, fmt.Errorf("%w: no preference saved under this key", plugin.ErrNotFound)
	}
	if err != nil {
		return Preference{}, err
	}
	return sc.toPreference(p), nil
}

// ListPreferences returns the scope's preferences under prefix ("" for all).
func ListPreferences(ctx context.Context, prefs store.PreferenceStore, sc PreferenceScope, prefix string) ([]Preference, error) {
	if prefix != "" && (len(prefix) > MaxPreferenceKeyLen || !preferencePrefixRe.MatchString(prefix)) {
		return nil, invalidPreferenceKey()
	}
	list, err := prefs.List(ctx, sc.UserID, sc.ConnectionID, sc.storedKey(prefix))
	if err != nil {
		return nil, err
	}
	out := make([]Preference, 0, len(list))
	for _, p := range list {
		out = append(out, sc.toPreference(p))
	}
	return out, nil
}

// SetPreference stores value (any JSON) under key and reports whether it
// changed. Writing the value already stored is a no-op, so a client that saves
// the same layout again leaves neither a write nor an audit row.
func SetPreference(ctx context.Context, prefs store.PreferenceStore, sc PreferenceScope, key string, value json.RawMessage) (Preference, bool, error) {
	if !ValidPreferenceKey(key) {
		return Preference{}, false, invalidPreferenceKey()
	}
	canonical, err := canonicalJSON(value)
	if err != nil {
		return Preference{}, false, fmt.Errorf("%w: preference value must be JSON", plugin.ErrInvalidInput)
	}
	if len(canonical) > MaxPreferenceBytes {
		return Preference{}, false, fmt.Errorf("%w: preference value is larger than %d bytes", plugin.ErrTooLarge, MaxPreferenceBytes)
	}
	stored := sc.storedKey(key)
	current, err := prefs.Get(ctx, sc.UserID, stored)
	if err == nil && current.Value == string(canonical) {
		return sc.toPreference(current), false, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return Preference{}, false, err
	}
	p := models.Preference{UserID: sc.UserID, Key: stored, ConnectionID: sc.ConnectionID, Value: string(canonical)}
	if err := prefs.Put(ctx, &p, sc.limit()); err != nil {
		if errors.Is(err, store.ErrLimitReached) {
			return Preference{}, false, fmt.Errorf("%w: at most %d preferences here", plugin.ErrTooLarge, sc.limit())
		}
		return Preference{}, false, err
	}
	return sc.toPreference(p), true, nil
}

func (sc PreferenceScope) limit() int {
	if sc.ConnectionID == "" {
		return MaxPreferencesPerUser
	}
	return MaxPreferencesPerConnection
}

// canonicalJSON gives one spelling per value: object keys sorted, numbers in
// one exact form (1.0 and 1 are the same), no whitespace. Two writes of the
// same value then compare equal however the client built them.
func canonicalJSON(raw json.RawMessage) ([]byte, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, errors.New("empty")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("trailing data")
	}
	return json.Marshal(normalizeNumbers(v))
}

func normalizeNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		return json.Number(canonicalNumber(string(t)))
	case map[string]any:
		for k, item := range t {
			t[k] = normalizeNumbers(item)
		}
	case []any:
		for i, item := range t {
			t[i] = normalizeNumbers(item)
		}
	}
	return v
}

// maxCanonicalExponent bounds the exponents canonicalNumber rewrites; past it
// a literal is kept as written, so the digit and point arithmetic below can
// never overflow.
const maxCanonicalExponent = 100_000

// canonicalNumber rewrites a JSON number literal exactly, without a float in
// between, so no digit is lost however large or precise it is: significant
// digits without leading or trailing zeros, then plain notation for moderate
// magnitudes and d.ddde±n beyond them.
func canonicalNumber(lit string) string {
	sign := ""
	body := lit
	if strings.HasPrefix(body, "-") {
		sign, body = "-", body[1:]
	}
	mantissa, expPart, hasExp := strings.Cut(strings.ToLower(body), "e")
	exp := 0
	if hasExp {
		e, err := strconv.Atoi(expPart)
		if err != nil || e > maxCanonicalExponent || e < -maxCanonicalExponent {
			return lit
		}
		exp = e
	}
	intPart, frac, _ := strings.Cut(mantissa, ".")
	digits := strings.TrimLeft(intPart+frac, "0")
	exp -= len(frac)
	trimmed := strings.TrimRight(digits, "0")
	exp += len(digits) - len(trimmed)
	digits = trimmed
	if digits == "" {
		return "0"
	}
	// The value is digits × 10^exp; point is where its decimal point falls.
	point := len(digits) + exp
	switch {
	case exp >= 0 && point <= 21:
		return sign + digits + strings.Repeat("0", exp)
	case exp < 0 && point > 0:
		return sign + digits[:point] + "." + digits[point:]
	case exp < 0 && point > -6:
		return sign + "0." + strings.Repeat("0", -point) + digits
	}
	out := sign + digits[:1]
	if len(digits) > 1 {
		out += "." + digits[1:]
	}
	return out + "e" + strconv.Itoa(point-1)
}

// DeletePreference removes key and reports whether it existed.
func DeletePreference(ctx context.Context, prefs store.PreferenceStore, sc PreferenceScope, key string) (bool, error) {
	if !ValidPreferenceKey(key) {
		return false, invalidPreferenceKey()
	}
	stored := sc.storedKey(key)
	if _, err := prefs.Get(ctx, sc.UserID, stored); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, prefs.Delete(ctx, sc.UserID, stored)
}
