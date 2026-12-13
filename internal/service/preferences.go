package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// MaxPreferenceKeyLen leaves room for the connection prefix of a stored key,
// since MySQL keeps a string primary key in 191 characters.
const MaxPreferenceKeyLen = 128

const (
	MaxPreferenceBytes    = 16 << 10
	MaxPreferencesPerUser = 500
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

// Preference is one stored value as the API returns it.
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
	var compact bytes.Buffer
	if len(value) == 0 || json.Compact(&compact, value) != nil {
		return Preference{}, false, fmt.Errorf("%w: preference value must be JSON", plugin.ErrInvalidInput)
	}
	if compact.Len() > MaxPreferenceBytes {
		return Preference{}, false, fmt.Errorf("%w: preference value is larger than %d bytes", plugin.ErrTooLarge, MaxPreferenceBytes)
	}
	stored := sc.storedKey(key)
	current, err := prefs.Get(ctx, sc.UserID, stored)
	switch {
	case err == nil:
		if current.Value == compact.String() {
			return sc.toPreference(current), false, nil
		}
	case errors.Is(err, store.ErrNotFound):
		n, err := prefs.Count(ctx, sc.UserID)
		if err != nil {
			return Preference{}, false, err
		}
		if n >= MaxPreferencesPerUser {
			return Preference{}, false, fmt.Errorf("%w: at most %d preferences per user", plugin.ErrTooLarge, MaxPreferencesPerUser)
		}
	default:
		return Preference{}, false, err
	}
	p := models.Preference{UserID: sc.UserID, Key: stored, ConnectionID: sc.ConnectionID, Value: compact.String()}
	if err := prefs.Set(ctx, &p); err != nil {
		return Preference{}, false, err
	}
	return sc.toPreference(p), true, nil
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
