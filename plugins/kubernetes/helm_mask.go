package kubernetes

import (
	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const helmMaskedNote = "# Values under secret-like keys are masked. Reveal values to see them; the reveal is audited.\n"

// maskSecretValues copies Helm values with every value under a secret-like key
// masked, and the value of a {name, value} pair whose name is secret-like (an
// env entry such as {name: DB_PASSWORD, value: ...}). Key names alone can't
// catch every secret, so the audited reveal route stays the real control.
func maskSecretValues(values map[string]any) (any, int) {
	patterns := sqldb.DefaultRedactColumnPatterns()
	masked := 0
	var walk func(v any, secret bool) any
	walk = func(v any, secret bool) any {
		switch t := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(t))
			pairName, _ := t["name"].(string)
			namedSecret := pairName != "" && sqldb.RedactColumn(pairName, patterns)
			for k, child := range t {
				childSecret := secret || sqldb.RedactColumn(k, patterns) || (namedSecret && k == "value")
				out[k] = walk(child, childSecret)
			}
			return out
		case []any:
			out := make([]any, len(t))
			for i, child := range t {
				out[i] = walk(child, secret)
			}
			return out
		case nil:
			return nil
		default:
			if secret {
				masked++
				return plugin.RedactedValue
			}
			return v
		}
	}
	return walk(values, false), masked
}
