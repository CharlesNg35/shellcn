package service

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"maps"

	"github.com/charlesng35/shellcn/internal/models"
)

// ReachChanged reports whether an update changes how the connection is reached
// or recorded: its transport, any config value, any secret or the recording
// policy. Its name, environment and assistant settings do not, so saving only
// those leaves live sessions open.
func (s *ConnectionService) ReachChanged(ctx context.Context, before, after models.Connection) bool {
	if before.Transport != after.Transport || !maps.Equal(before.Recording, after.Recording) {
		return true
	}
	if !sameJSON(before.Config, after.Config) {
		return true
	}
	return !s.sameSecrets(ctx, before.Secrets, after.Secrets)
}

// Config maps round-trip through JSON in the store, so numbers may be float64
// on one side and int on the other; their JSON forms compare equal.
func sameJSON(a, b map[string]any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// A re-entered secret is encrypted afresh, so equal ciphertext is not required:
// values that decrypt to the same plaintext are the same secret.
func (s *ConnectionService) sameSecrets(ctx context.Context, a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for key, ct := range a {
		other, ok := b[key]
		if !ok {
			return false
		}
		if bytes.Equal(ct, other) {
			continue
		}
		pa, errA := s.vault.Decrypt(ctx, ct)
		pb, errB := s.vault.Decrypt(ctx, other)
		if errA != nil || errB != nil || subtle.ConstantTimeCompare(pa, pb) != 1 {
			return false
		}
	}
	return true
}
