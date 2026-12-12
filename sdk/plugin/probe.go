package plugin

import "context"

// FieldProbe lets a connection form fetch a field's value from the target
// before the connection is saved, e.g. trust-on-first-use of an SSH host key.
// The user reviews the probed value and confirms before it is applied. The
// plugin must implement ConfigProber.
type FieldProbe struct {
	// Label names the fetch button, e.g. "Fetch host key".
	Label string `json:"label"`
	// ConfirmLabel names the button that applies the probed value.
	ConfirmLabel string `json:"confirmLabel,omitempty"`
	// Requires lists the config keys that must be filled before probing.
	Requires []string `json:"requires,omitempty"`
}

// ProbeDetail is one labeled fact shown to the user for review.
type ProbeDetail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ProbeResult is what a probe found. Value is written into the field once the
// user confirms; Details are shown for review (e.g. the key fingerprint).
type ProbeResult struct {
	Value   any           `json:"value"`
	Summary string        `json:"summary,omitempty"`
	Details []ProbeDetail `json:"details,omitempty"`
}

// ProbeRequest carries the non-secret config the user has entered so far and
// the core-built transport for the chosen mode.
type ProbeRequest struct {
	Field  string
	Config map[string]any
	Net    NetTransport
}

// ConfigProber is an optional plugin capability backing FieldProbe.
type ConfigProber interface {
	ProbeConfig(ctx context.Context, req ProbeRequest) (ProbeResult, error)
}
