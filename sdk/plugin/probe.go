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
	// Target lists the non-secret config keys naming the probed endpoint (e.g.
	// host and port). The core records them in the audit log of every probe.
	Target []string `json:"target,omitempty"`
	// Exclusive makes the probe the only way to fill the field: the form shows
	// the value read-only, so a typo cannot corrupt what the probe recorded.
	// When a save is refused only over such fields, the form runs the probe as
	// the next step instead of reporting an error.
	Exclusive bool `json:"exclusive,omitempty"`
}

// ProbeMatch is the plugin's verdict on how the probed value relates to the
// value the field currently holds, compared by identity rather than text.
type ProbeMatch string

const (
	ProbeMatchNew     ProbeMatch = "new"
	ProbeMatchSame    ProbeMatch = "same"
	ProbeMatchChanged ProbeMatch = "changed"
)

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
	Match   ProbeMatch    `json:"match,omitempty"`
	// Note is the plugin's advice on checking this result before applying it.
	// When set it replaces the core's default advice, which is written for
	// pinning a server's identity key.
	Note string `json:"note,omitempty"`
}

// ProbeRequest carries the non-secret config the user has entered so far
// (including the field's current value, so the plugin can report Match) and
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
