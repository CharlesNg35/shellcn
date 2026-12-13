package plugin

import (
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
	if f.Pin && (f.Secret || (f.Type != FieldText && f.Type != FieldTextarea)) {
		add("%s: field %q is a pin and must be a non-secret text or textarea field", ctx, where)
	}
	if f.AdminOnly && (f.Secret || (f.Type != FieldText && f.Type != FieldTextarea)) {
		add("%s: field %q is admin-only and must be a non-secret text or textarea field", ctx, where)
	}
	if f.Probe != nil && strings.TrimSpace(f.Probe.Label) == "" {
		add("%s: field %q probe is missing a label", ctx, where)
	}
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
		if f.Pin && strings.Contains(where, ".") {
			add("config: field %q is a pin; pins are only supported on top-level fields", where)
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
