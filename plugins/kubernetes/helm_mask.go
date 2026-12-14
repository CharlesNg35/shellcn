package kubernetes

import "github.com/charlesng35/shellcn/sdk/plugin"

const helmMaskedNote = "# Values that look secret are masked. Reveal values to see them; the reveal is audited.\n"

// maskSecretValues copies Helm values with every value under a secret-like key
// masked, the value of a {name, value} pair whose name is secret-like (an env
// entry such as {name: DB_PASS, value: ...}), and the secret inside any other
// string (an inline PEM key, a URL or DSN password). Neither rule catches every
// secret, so the audited reveal route stays the real control.
func maskSecretValues(values map[string]any) (any, int) {
	masked := 0
	var walk func(v any, secret bool) any
	walk = func(v any, secret bool) any {
		switch t := v.(type) {
		case map[string]any:
			out := make(map[string]any, len(t))
			pairName, _ := t["name"].(string)
			namedSecret := pairName != "" && plugin.IsSecretKey(pairName)
			for k, child := range t {
				out[k] = walk(child, secret || plugin.IsSecretKey(k) || (namedSecret && k == "value"))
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
		case string:
			if secret {
				masked++
				return plugin.RedactedValue
			}
			if m := plugin.MaskSecretValue(t); m != t {
				masked++
				return m
			}
			return t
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
