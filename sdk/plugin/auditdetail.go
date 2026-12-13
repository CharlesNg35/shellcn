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
	if key == "" || len(key) > AuditDetailMaxKey || IsReservedAuditKey(key) {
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

// reservedAuditKeys name what the core itself records about a request, with
// case and the separators "._-" ignored.
var reservedAuditKeys = map[string]bool{
	"path": true, "connection": true, "connectionid": true, "actor": true,
	"actorid": true, "user": true, "userid": true, "username": true,
	"route": true, "routeid": true, "event": true, "risk": true,
	"result": true, "error": true, "source": true, "turn": true,
	"turnid": true, "session": true, "sessionid": true, "ip": true,
	"time": true, "timestamp": true, "remoteaddr": true, "id": true,
	"params":    true,
	"confirmed": true,
}

// IsReservedAuditKey reports whether an audit detail key would stand for one
// of the core's own audit fields. The gateway drops such keys from every
// plugin, in-process or external.
func IsReservedAuditKey(key string) bool {
	norm := strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' {
			return -1
		}
		return unicode.ToLower(r)
	}, key)
	return reservedAuditKeys[norm]
}
