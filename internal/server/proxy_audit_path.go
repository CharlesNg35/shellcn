package server

import (
	"math"
	"path"
	"strings"
	"unicode/utf8"
)

const redactedSegment = "[redacted]"

// auditProxyPath is a proxied request's raw (still escaped) path as audited:
// matrix parameters dropped, secret-looking segments redacted, and bounded.
// Working on the escaped form keeps an encoded "/" inside its segment.
func auditProxyPath(raw string) string {
	segs := strings.Split(stripMatrixParams(raw), "/")
	for i, seg := range segs {
		segs[i] = auditPathSegment(seg, i == len(segs)-1)
	}
	return boundAuditText(strings.Join(segs, "/"))
}

// auditPathSegment redacts a segment that looks like a token, key or session
// id. A hash-named asset file (main.4f9a1c2e.js) stays readable.
func auditPathSegment(seg string, last bool) string {
	if last && staticAssetExts[strings.ToLower(path.Ext(seg))] && !secretLike(strings.TrimSuffix(seg, path.Ext(seg)), true) {
		return seg
	}
	if secretLike(seg, false) {
		return redactedSegment
	}
	return seg
}

// secretLike judges by length and character entropy rather than by shape, so
// hex keys, base64, JWTs and vendor tokens are caught alike; a lower-case
// word slug (kubernetes-overview) is never a secret.
func secretLike(seg string, assetName bool) bool {
	n := utf8.RuneCountInString(seg)
	if n < 12 || isWordSlug(seg) {
		return false
	}
	if assetName {
		return n >= 24 && charEntropy(seg) >= 3.5
	}
	if strings.ContainsAny(seg, "0123456789") {
		return charEntropy(seg) >= 3.0
	}
	// Without digits, camelCase API names stay under 4 bits per character
	// while random or base64 text of this length is well above.
	return n >= 20 && charEntropy(seg) >= 4.0
}

func isWordSlug(seg string) bool {
	word := false
	for _, r := range seg {
		switch {
		case r >= 'a' && r <= 'z':
			word = true
		case (r == '-' || r == '_' || r == '.') && word:
			word = false
		default:
			return false
		}
	}
	return word
}

// charEntropy is the Shannon entropy of seg's characters, in bits per character.
func charEntropy(seg string) float64 {
	counts := map[rune]int{}
	n := 0
	for _, r := range seg {
		counts[r]++
		n++
	}
	var h float64
	for _, c := range counts {
		p := float64(c) / float64(n)
		h -= p * math.Log2(p)
	}
	return h
}

func boundAuditText(s string) string {
	if utf8.RuneCountInString(s) > proxyAuditPathLimit {
		return string([]rune(s)[:proxyAuditPathLimit]) + "…"
	}
	return s
}
