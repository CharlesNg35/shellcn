package kubernetes

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// A masked Secret value reads "<redacted:fp>", where fp is a keyed digest of
// the stored value. The editor's loaded text then changes whenever a value
// changes, so a concurrent edit to a Secret is a save conflict, while the key
// (random per session, never sent) keeps the digest from confirming a guessed
// value. A bare "<redacted>" is still accepted as "keep the stored value".
const (
	redactedValue  = "<redacted>"
	redactedPrefix = "<redacted:"
)

func isMasked(value any) bool {
	s, ok := value.(string)
	return ok && (s == redactedValue || strings.HasPrefix(s, redactedPrefix) && strings.HasSuffix(s, ">"))
}

// secretMasker renders masked values; a nil masker means the kind is not
// redacted.
type secretMasker struct{ key []byte }

func (m *secretMasker) mask(value any) string {
	mac := hmac.New(sha256.New, m.key)
	_, _ = fmt.Fprint(mac, value)
	return redactedPrefix + hex.EncodeToString(mac.Sum(nil)[:6]) + ">"
}

// masker returns the session's masker for a redacted kind, or nil.
func (s *Session) masker(redact bool) *secretMasker {
	if !redact {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maskKey == nil {
		s.maskKey = make([]byte, 32)
		_, _ = rand.Read(s.maskKey)
	}
	return &secretMasker{key: s.maskKey}
}
