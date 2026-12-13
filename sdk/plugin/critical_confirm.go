package plugin

// ConfirmHeader carries what a person typed to confirm a critical request,
// percent-encoded. The gateway refuses a critical request without it, whoever
// sends it, so a direct API call confirms as deliberately as the UI does.
const ConfirmHeader = "X-ShellCN-Confirm"

// ConfirmHeaderMaxBytes caps the encoded confirmation.
const ConfirmHeaderMaxBytes = 512

// Confirmation is what one request must carry to run.
type Confirmation struct {
	// Required is set for a critical request.
	Required bool
	// Count is set when the request names several targets in its one list of
	// ids; the confirmation must then be that number, as the UI asks for a
	// selection.
	Count int
}

// ConfirmationFor is the confirmation a request with the given input needs,
// judged on the values the handler will read.
func (r Route) ConfirmationFor(input map[string]any) Confirmation {
	if !r.IsCritical(input) {
		return Confirmation{}
	}
	return Confirmation{Required: true, Count: targetListLen(r.Input.RequestValues(input))}
}

// RequestConfirmation is ConfirmationFor over the request's own input.
func (r Route) RequestConfirmation(rc *RequestContext) (Confirmation, error) {
	if !r.Critical && r.CriticalWhen == nil {
		return Confirmation{}, nil
	}
	values, err := rc.inputValues()
	if err != nil {
		return Confirmation{}, err
	}
	return r.ConfirmationFor(values), nil
}

// targetListLen is the length of the request's one list of scalar ids, when it
// has exactly one and it holds more than one target.
func targetListLen(values map[string]any) int {
	lists, n := 0, 0
	for _, v := range values {
		if items, ok := scalarList(v); ok {
			lists++
			n = items
		}
	}
	if lists != 1 || n < 2 {
		return 0
	}
	return n
}

func scalarList(v any) (int, bool) {
	switch items := v.(type) {
	case []string:
		return len(items), true
	case []any:
		for _, item := range items {
			switch item.(type) {
			case string, float64, int, int64:
			default:
				return 0, false
			}
		}
		return len(items), true
	}
	return 0, false
}
