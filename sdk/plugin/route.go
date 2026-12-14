package plugin

import "time"

// Method is the HTTP verb (or WS) a route is mounted under.
type Method string

const (
	MethodGet    Method = "GET"
	MethodPost   Method = "POST"
	MethodPut    Method = "PUT"
	MethodPatch  Method = "PATCH"
	MethodDelete Method = "DELETE"
	MethodWS     Method = "WS"
)

// RiskLevel is enforced by the route wrapper and projected (read-only) to the UI.
type RiskLevel string

const (
	RiskSafe        RiskLevel = "safe"        // read-only (list, describe)
	RiskWrite       RiskLevel = "write"       // create/update
	RiskDestructive RiskLevel = "destructive" // delete, truncate, restore
	RiskPrivileged  RiskLevel = "privileged"  // shell, exec, raw socket
)

// Rank orders risk levels from safe (1) to privileged (4); 0 is not a level.
func (r RiskLevel) Rank() int {
	switch r {
	case RiskSafe:
		return 1
	case RiskWrite:
		return 2
	case RiskDestructive:
		return 3
	case RiskPrivileged:
		return 4
	default:
		return 0
	}
}

// Handler is a plugin's pure business logic for an HTTP route. It never sees
// http.ResponseWriter, status codes, headers, cookies, or auth.
type Handler func(rc *RequestContext) (any, error)

// StreamHandler is a plugin's logic for a WS route, bridging to the browser.
type StreamHandler func(rc *RequestContext, client ClientStream) error

// Route is a typed server endpoint with the metadata the core enforces. It is
// the ONE behavior mechanism: no HandleAction, no plugin-owned HTTP.
type Route struct {
	ID         string    `json:"id"`
	Method     Method    `json:"method"`
	Path       string    `json:"path"`
	Permission string    `json:"permission"`
	Risk       RiskLevel `json:"risk"`
	// Critical marks a destructive operation with a wide blast radius (drop a
	// database, delete a namespace); the UI asks the user to type the target's
	// name before running it, and the gateway refuses the request (428)
	// unless it carries what was typed in ConfirmHeader, so a direct API call
	// confirms too. Only HTTP routes can be critical: a stream confirms
	// in-band, holding the operation and asking over the stream itself, as
	// QueryStream does with QueryPolicy and its requiresConfirmation frame.
	Critical bool `json:"critical,omitempty"`
	// CriticalWhen makes a destructive route critical only for the requests
	// whose input matches, e.g. delete-all or delete-by-filter but not
	// delete-by-ids, or a real run but not a dry run. It is evaluated over the
	// request body (the route Input's values), by the renderer and the AI
	// tools alike. Use Critical for a route that is always critical.
	CriticalWhen *Condition `json:"criticalWhen,omitempty"`
	// ConfirmTarget is the request value a person types to confirm a critical
	// request; the gateway derives the phrase from it and compares. The zero
	// value is the last path parameter.
	ConfirmTarget ConfirmTarget `json:"confirmTarget,omitzero"`
	// Reversible marks a critical route whose effect can be undone by another
	// operation (a rollback that can roll forward again). The confirmation
	// still asks for the typed phrase; it only stops saying the action cannot
	// be undone. Only a critical route may declare it.
	Reversible bool    `json:"reversible,omitempty"`
	AuditEvent string  `json:"auditEvent"`
	Input      *Schema `json:"input,omitempty"`
	// Redact lists response keys the core replaces with RedactedValue before
	// the response leaves the server. A dotted path descends into objects and
	// applies to every element of a list on the way; the last segment may be
	// a case-insensitive glob over key names ("config.*password*"). Only
	// non-stream routes
	// feeding read-only panels may redact (a masked value must never be edited
	// and saved back).
	Redact []string `json:"redact,omitempty"`
	// RedactWhen masks a field only in the objects whose values match a
	// condition (name/value tables). The same route restrictions apply.
	RedactWhen []RedactWhen `json:"redactWhen,omitempty"`
	// RedactCredentials lists response paths (Redact's syntax) whose string
	// values keep their text but have embedded credentials masked, see
	// MaskSecretValue: a connection URL, a DSN, an env value. The same route
	// restrictions apply.
	RedactCredentials []string `json:"redactCredentials,omitempty"`
	// ShowOnce lists response paths (Redact's syntax) holding a secret the
	// user sees once, such as a created API key or token: the renderer shows it
	// with a copy button and drops it when closed, the response is never
	// cached, and the AI is never offered the route. The plugin must keep the
	// value out of its audit details.
	ShowOnce []string `json:"showOnce,omitempty"`
	// RevealsSecret marks a GET route returning a redacted value on explicit
	// request. It must be privileged; the core never offers it to the AI and
	// sends its response with Cache-Control: no-store.
	RevealsSecret bool `json:"revealsSecret,omitempty"`

	Timeout time.Duration `json:"timeout,omitempty"`

	Handle Handler       `json:"-"`
	Stream StreamHandler `json:"-"`
}

// IsCritical reports whether a request with the given input is critical,
// judged on the values the handler will read (Schema.RequestValues).
func (r Route) IsCritical(input map[string]any) bool {
	return isCritical(r.Critical, r.CriticalWhen, r.Input, input)
}

func isCritical(critical bool, when *Condition, schema *Schema, input map[string]any) bool {
	return critical || (when != nil && when.Matches(schema.RequestValues(input)))
}

// IsStream reports whether the route is a WebSocket route.
func (r Route) IsStream() bool { return r.Method == MethodWS }
