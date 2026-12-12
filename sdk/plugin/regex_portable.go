package plugin

import (
	"fmt"
	"regexp"
	"strings"
	"sync"
)

// portableEscapes are the escapes that mean the same in RE2 and in a browser
// RegExp compiled with the "u" flag. \s and \S are left out on purpose: they
// match Unicode spaces in browsers but only ASCII spaces in RE2.
const portableEscapes = `^$\.*+?()[]{}|/dDwWbBnrtfvx`

// portablePattern accepts a regex only when Go's RE2 compiles it and the
// browser's RegExp (with the "u" flag) reads it the same way. RE2-only syntax
// (inline flags, (?P<name>), \A, \z, \Q…\E, \p{…}, POSIX classes, \x{…}) and
// escapes that differ or are invalid in Unicode mode are rejected. JS-only
// syntax (lookaround, backreferences) already fails to compile in RE2.
func portablePattern(pattern string) error {
	if _, err := regexp.Compile(pattern); err != nil {
		return err
	}
	inClass := false
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '\\':
			if i+1 >= len(pattern) {
				continue
			}
			if err := checkEscape(pattern, i, inClass); err != nil {
				return err
			}
			i++
		case '(':
			if inClass {
				continue
			}
			if strings.HasPrefix(pattern[i:], "(?P<") {
				return fmt.Errorf("use (?<name>…) instead of (?P<name>…)")
			}
			if strings.HasPrefix(pattern[i:], "(?") && i+2 < len(pattern) && strings.ContainsRune("imsU-", rune(pattern[i+2])) {
				return fmt.Errorf("inline flags are not supported by browsers")
			}
		case '[':
			if strings.HasPrefix(pattern[i:], "[:") && (inClass || strings.HasPrefix(pattern[i+1:], "[:")) {
				return fmt.Errorf("POSIX character classes are not supported by browsers")
			}
			if inClass {
				continue
			}
			inClass = true
			// A ']' right after '[' or '[^' is a literal, not the class end.
			if strings.HasPrefix(pattern[i+1:], "^") {
				i++
			}
			if strings.HasPrefix(pattern[i+1:], "]") {
				i++
			}
		case ']':
			inClass = false
		}
	}
	return nil
}

func checkEscape(pattern string, i int, inClass bool) error {
	next := pattern[i+1]
	switch {
	case next == 's' || next == 'S':
		return fmt.Errorf(`\%c matches Unicode spaces in browsers but ASCII spaces on the server; list the characters instead (e.g. [ \t\r\n\f\v])`, next)
	case next == 'x' && i+2 < len(pattern) && pattern[i+2] == '{':
		return fmt.Errorf(`\x{…} is not supported by browsers`)
	case next == '-' && inClass:
		return nil
	case strings.IndexByte(portableEscapes, next) >= 0:
		return nil
	}
	return fmt.Errorf(`\%c is not supported by browsers`, next)
}

var compiledPatterns sync.Map

// compiledPattern returns the cached RE2 program for a validator pattern.
func compiledPattern(pattern string) (*regexp.Regexp, error) {
	if re, ok := compiledPatterns.Load(pattern); ok {
		return re.(*regexp.Regexp), nil
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, err
	}
	compiledPatterns.Store(pattern, re)
	return re, nil
}
