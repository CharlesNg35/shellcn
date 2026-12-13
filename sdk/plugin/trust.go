package plugin

import "fmt"

// TrustChallenge describes a server identity the user has not trusted yet,
// such as a self-signed certificate. Trusting it stores Value in the
// connection config field Field, so later connections pin that identity.
// Mismatch marks an identity that differs from the pinned Expected one: the
// server changed, or the connection is intercepted. Expected is the pinned
// identity in Value's fingerprint format, never raw key or certificate
// material, so the two can be compared and audited.
type TrustChallenge struct {
	Field       string `json:"field"`
	Value       string `json:"value"`
	Kind        string `json:"kind"`
	Subject     string `json:"subject,omitempty"`
	Issuer      string `json:"issuer,omitempty"`
	NotAfter    string `json:"notAfter,omitempty"`
	Mismatch    bool   `json:"mismatch,omitempty"`
	Expected    string `json:"expected,omitempty"`
	Description string `json:"description,omitempty"`
}

// UntrustedError rejects a connection whose server identity is not pinned.
// It unwraps to ErrUnauthorized so the boundary maps it like any refused login.
type UntrustedError struct {
	Challenge TrustChallenge
}

func (e *UntrustedError) Error() string {
	if e.Challenge.Mismatch {
		return fmt.Sprintf("server %s %s does not match the pinned value; the server identity changed or the connection is intercepted", e.Challenge.Kind, e.Challenge.Value)
	}
	return fmt.Sprintf("server %s %s is not trusted yet; verify it and trust it to connect", e.Challenge.Kind, e.Challenge.Value)
}

func (e *UntrustedError) Unwrap() error { return ErrUnauthorized }
