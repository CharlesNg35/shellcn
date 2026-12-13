package kubernetes

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// fieldFilter is a list control served by the apiserver: its param selects on
// Field, and only the declared Values are accepted.
type fieldFilter struct {
	Field  string
	Values []string
}

// controlSelector turns the kind's control params on this request into a field
// selector. The core doesn't check a control's value, so each is allowlisted
// here: anything else would rewrite the selector.
func controlSelector(rc *plugin.RequestContext, k kind) (string, error) {
	params := make([]string, 0, len(k.selectors))
	for param := range k.selectors {
		params = append(params, param)
	}
	slices.Sort(params)
	var parts []string
	for _, param := range params {
		v := rc.Param(param)
		if v == "" {
			continue
		}
		f := k.selectors[param]
		if !slices.Contains(f.Values, v) {
			return "", fmt.Errorf("%w: %s must be one of %s", plugin.ErrInvalidInput, param, strings.Join(f.Values, ", "))
		}
		parts = append(parts, f.Field+"="+v)
	}
	return strings.Join(parts, ","), nil
}
