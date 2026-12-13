package rdp

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	tlsModePinned   = "pinned"
	tlsModeCA       = "ca"
	tlsModeInsecure = "insecure"

	fieldTLSMode        = "tls_verification"
	fieldTLSFingerprint = "tls_fingerprint"
)

type tlsPolicy struct {
	mode string
	pin  string
}

// verifier returns the check certGuard runs on the server chain. Pinned mode
// compares the leaf certificate's SHA-256 fingerprint, so self-signed RDP
// certificates (the common case) can be trusted on first use.
func (p tlsPolicy) verifier(host string) func([]*x509.Certificate) error {
	switch p.mode {
	case tlsModeInsecure:
		return func([]*x509.Certificate) error { return nil }
	case tlsModeCA:
		return func(chain []*x509.Certificate) error {
			inter := x509.NewCertPool()
			for _, c := range chain[1:] {
				inter.AddCert(c)
			}
			if _, err := chain[0].Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter}); err != nil {
				return fmt.Errorf("%w: rdp server certificate is not trusted by the system: %w", plugin.ErrUnauthorized, err)
			}
			return nil
		}
	default:
		return func(chain []*x509.Certificate) error {
			got := certFingerprint(chain[0])
			want := normalizeFingerprint(p.pin)
			if want != "" && subtle.ConstantTimeCompare([]byte(normalizeFingerprint(got)), []byte(want)) == 1 {
				return nil
			}
			return &plugin.UntrustedError{Challenge: plugin.TrustChallenge{
				Field:    fieldTLSFingerprint,
				Value:    got,
				Kind:     "certificate",
				Subject:  chain[0].Subject.String(),
				Issuer:   chain[0].Issuer.String(),
				NotAfter: chain[0].NotAfter.UTC().Format(time.RFC3339),
				Mismatch: want != "",
				Expected: pinnedFingerprint(want),
				Description: "Compare this SHA-256 fingerprint with the one on the RDP server " +
					"(for Windows: the Remote Desktop certificate in the computer's certificate store).",
			}}
		}
	}
}

// certFingerprint formats the SHA-256 of the DER certificate the way Windows
// and OpenSSL print it: colon-separated upper-case hex.
func certFingerprint(c *x509.Certificate) string {
	sum := sha256.Sum256(c.Raw)
	return formatFingerprint(hex.EncodeToString(sum[:]))
}

func formatFingerprint(hexed string) string {
	hexed = strings.ToUpper(hexed)
	parts := make([]string, 0, len(hexed)/2+1)
	for i := 0; i < len(hexed); i += 2 {
		parts = append(parts, hexed[i:min(i+2, len(hexed))])
	}
	return "SHA256:" + strings.Join(parts, ":")
}

func pinnedFingerprint(normalized string) string {
	if normalized == "" {
		return ""
	}
	return formatFingerprint(normalized)
}

func normalizeFingerprint(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, "SHA256:")
	return strings.NewReplacer(":", "", " ", "", "-", "").Replace(s)
}

func parseTLSPolicy(mode, pin string) (tlsPolicy, error) {
	switch mode = strings.TrimSpace(mode); mode {
	case "":
		mode = tlsModePinned
	case tlsModePinned, tlsModeCA, tlsModeInsecure:
	default:
		return tlsPolicy{}, fmt.Errorf("%w: unsupported certificate verification mode", plugin.ErrInvalidInput)
	}
	if mode == tlsModePinned && pin != "" {
		if n := normalizeFingerprint(pin); len(n) != 64 || strings.Trim(n, "0123456789ABCDEF") != "" {
			return tlsPolicy{}, fmt.Errorf("%w: certificate fingerprint must be a SHA-256 hash", plugin.ErrInvalidInput)
		}
	}
	return tlsPolicy{mode: mode, pin: pin}, nil
}
