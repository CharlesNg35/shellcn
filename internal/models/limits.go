package models

import (
	"fmt"
	"unicode/utf8"
)

// Lengths every store enforces alike. They fit the bounded key columns MySQL
// needs, so a value the store accepts is never truncated or refused there
// alone.
const (
	MaxUsernameLength           = 191
	MaxInvitationEmailLength    = 191
	MaxPluginStorageScopeLength = 153
)

// CheckLength returns ErrInvalidInput when value is longer than max characters.
func CheckLength(field, value string, limit int) error {
	if utf8.RuneCountInString(value) > limit {
		return fmt.Errorf("%w: %s is longer than %d characters", ErrInvalidInput, field, limit)
	}
	return nil
}
