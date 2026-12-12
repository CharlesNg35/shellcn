package plugin

import (
	"fmt"
	"regexp"
	"strings"
)

// validateFieldRules checks the per-field declarations both the server and the
// browser evaluate, so a manifest cannot ship a rule only one side understands.
func validateFieldRules(ctx, where string, f Field, add func(string, ...any)) {
	for _, v := range f.Validators {
		if v.Type != ValidatorRegex {
			continue
		}
		pattern, ok := v.Value.(string)
		if !ok {
			add("%s: field %q regex validator value must be a string", ctx, where)
			continue
		}
		if err := portablePattern(pattern); err != nil {
			add("%s: field %q regex %q: %v", ctx, where, pattern, err)
		}
	}
	if (f.OptionValue != "" || f.OptionLabel != "") && f.OptionsSource == nil {
		add("%s: field %q declares optionValue/optionLabel without an optionsSource", ctx, where)
	}
	if f.Probe != nil && strings.TrimSpace(f.Probe.Label) == "" {
		add("%s: field %q probe is missing a label", ctx, where)
	}
}

var nonPortableEscapes = map[byte]string{
	'A': `\A`, 'z': `\z`, 'Q': `\Q`, 'E': `\E`, 'C': `\C`, 'p': `\p`, 'P': `\P`,
}

// portablePattern accepts a regex only when Go's RE2 compiles it and the
// browser's RegExp reads it the same way: RE2-only syntax (inline flags,
// (?P<name>), \A, \z, \Q…\E, \p{…}, POSIX classes, \x{…}) is rejected. JS-only
// syntax (lookaround, backreferences) already fails to compile in RE2.
func portablePattern(pattern string) error {
	if _, err := regexp.Compile(pattern); err != nil {
		return err
	}
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '\\':
			if i+1 >= len(pattern) {
				continue
			}
			next := pattern[i+1]
			if tok, bad := nonPortableEscapes[next]; bad {
				return fmt.Errorf("%s is not supported by browsers", tok)
			}
			if next == 'x' && i+2 < len(pattern) && pattern[i+2] == '{' {
				return fmt.Errorf(`\x{…} is not supported by browsers`)
			}
			i++
		case '(':
			if strings.HasPrefix(pattern[i:], "(?P<") {
				return fmt.Errorf("use (?<name>…) instead of (?P<name>…)")
			}
			if strings.HasPrefix(pattern[i:], "(?") && i+2 < len(pattern) && strings.ContainsRune("imsU-", rune(pattern[i+2])) {
				return fmt.Errorf("inline flags are not supported by browsers")
			}
		case '[':
			if strings.HasPrefix(pattern[i:], "[[:") || strings.HasPrefix(pattern[i:], "[^[:") {
				return fmt.Errorf("POSIX character classes are not supported by browsers")
			}
		}
	}
	return nil
}

// validateProbes checks that every probe's prerequisites are declared config
// fields; whether the plugin implements ConfigProber is checked at registration.
func validateProbes(schema Schema, add func(string, ...any)) {
	keys := map[string]Field{}
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			keys[f.Key] = f
		}
	}
	for _, g := range schema.Groups {
		for _, f := range g.Fields {
			if f.Probe == nil {
				continue
			}
			for _, req := range f.Probe.Requires {
				if _, ok := keys[req]; !ok {
					add("config: field %q probe requires unknown field %q", f.Key, req)
				}
			}
			if len(f.Probe.Target) == 0 {
				add("config: field %q probe must declare the target fields to audit", f.Key)
			}
			for _, key := range f.Probe.Target {
				target, ok := keys[key]
				switch {
				case !ok:
					add("config: field %q probe target references unknown field %q", f.Key, key)
				case target.Secret || target.Type == FieldPassword || target.Type == FieldCredentialRef:
					add("config: field %q probe target %q is secret and cannot be audited", f.Key, key)
				}
			}
		}
	}
	forEachField(schema, func(where string, f Field) {
		if f.Probe != nil && strings.Contains(where, ".") {
			add("config: field %q declares a probe; probes are only supported on top-level fields", where)
		}
	})
}

// HasProbes reports whether any top-level field declares a probe.
func (s Schema) HasProbes() bool {
	for _, g := range s.Groups {
		for _, f := range g.Fields {
			if f.Probe != nil {
				return true
			}
		}
	}
	return false
}

// forEachField walks every field, including composite sub-fields, with a
// dotted location.
func forEachField(schema Schema, fn func(where string, f Field)) {
	var walk func(prefix string, fields []Field)
	walk = func(prefix string, fields []Field) {
		for _, f := range fields {
			where := f.Key
			if prefix != "" {
				where = prefix + "." + f.Key
			}
			fn(where, f)
			walk(where, f.Fields)
			if f.Item != nil {
				walk(where, []Field{*f.Item})
			}
		}
	}
	for _, g := range schema.Groups {
		walk("", g.Fields)
	}
}
