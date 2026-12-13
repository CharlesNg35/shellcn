package plugin

import (
	"strings"
	"unicode"
)

// Limits on RequestContext.AuditDetail, so one route cannot flood or forge
// the audit log.
const (
	AuditDetailMaxKeys  = 32
	AuditDetailMaxKey   = 64
	AuditDetailMaxValue = 2048
)

// CleanAuditDetail returns the value as the audit log stores it, and false
// when the key is not acceptable. The gateway applies it again to whatever an
// external plugin sends back.
func CleanAuditDetail(key, value string) (string, bool) {
	if key == "" || len(key) > AuditDetailMaxKey {
		return "", false
	}
	for _, r := range key {
		if !auditKeyRune(r) {
			return "", false
		}
	}
	var b strings.Builder
	n := 0
	for _, r := range value {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' || r == unicode.ReplacementChar {
			continue
		}
		if n == AuditDetailMaxValue {
			b.WriteString("…")
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String(), true
}

func auditKeyRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	}
	return r == '.' || r == '_' || r == '-'
}
