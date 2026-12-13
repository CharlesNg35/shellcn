package plugin

import (
	"regexp"
	"strings"
)

var decimalText = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// IsDecimalText reports whether s (spaces trimmed) is a plain decimal number,
// optionally signed and with an exponent: the text a bigint or numeric value
// arrives as when a float would round it. The web client's lib/exactNumber
// accepts the same grammar.
func IsDecimalText(s string) bool {
	return decimalText.MatchString(strings.TrimSpace(s))
}
