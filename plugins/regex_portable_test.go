package plugins

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Manifest regexes run in Go (rc.Bind) and in the browser. These escapes mean
// different things in the two engines (ASCII in Go, Unicode in JS), so a
// pattern using them can pass in one place and fail in the other.
var unportableEscapes = []string{`\s`, `\S`, `\d`, `\D`, `\w`, `\W`, `\b`, `\B`}

var sqlPlugins = map[string]bool{"postgresql": true, "mysql": true}

func TestSQLManifestRegexesArePortable(t *testing.T) {
	for _, p := range allTestPlugins(t) {
		name := p.Manifest().Name
		if !sqlPlugins[name] {
			continue
		}
		schemas := map[string]plugin.Schema{"config": p.Manifest().Config}
		for _, r := range p.Routes() {
			if r.Input != nil {
				schemas["route "+r.ID] = *r.Input
			}
		}
		for where, schema := range schemas {
			for _, g := range schema.Groups {
				for _, f := range g.Fields {
					checkFieldRegexes(t, fmt.Sprintf("%s %s", name, where), f)
				}
			}
		}
	}
}

func checkFieldRegexes(t *testing.T, where string, f plugin.Field) {
	t.Helper()
	for _, v := range f.Validators {
		if v.Type != plugin.ValidatorRegex {
			continue
		}
		pattern, _ := v.Value.(string)
		if _, err := regexp.Compile(pattern); err != nil {
			t.Errorf("%s field %q: regex %q does not compile: %v", where, f.Key, pattern, err)
		}
		for _, esc := range unportableEscapes {
			if strings.Contains(strings.ReplaceAll(pattern, `\\`, ""), esc) {
				t.Errorf("%s field %q: regex %q uses %s", where, f.Key, pattern, esc)
			}
		}
	}
	for _, sub := range f.Fields {
		checkFieldRegexes(t, where, sub)
	}
	if f.Item != nil {
		checkFieldRegexes(t, where, *f.Item)
	}
}
