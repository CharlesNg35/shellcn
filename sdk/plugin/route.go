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
	// name before running it.
	Critical   bool    `json:"critical,omitempty"`
	AuditEvent string  `json:"auditEvent"`
	Input      *Schema `json:"input,omitempty"`
	// Redact lists response keys the core replaces with RedactedValue before
	// the response leaves the server. A dotted path descends into objects and
	// applies to every element of a list on the way. Only non-stream routes
	// feeding read-only panels may redact (a masked value must never be edited
	// and saved back).
	Redact []string `json:"redact,omitempty"`
	// RevealsSecret marks a GET route returning a redacted value on explicit
	// request. It must be privileged; the core never offers it to the AI and
	// sends its response with Cache-Control: no-store.
	RevealsSecret bool `json:"revealsSecret,omitempty"`

	Timeout time.Duration `json:"timeout,omitempty"`

	Handle Handler       `json:"-"`
	Stream StreamHandler `json:"-"`
}

// IsStream reports whether the route is a WebSocket route.
func (r Route) IsStream() bool { return r.Method == MethodWS }
