package plugin

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
)

// TLS modes, with libpq sslmode meaning.
const (
	TLSDisable    = "disable"
	TLSRequire    = "require"
	TLSVerifyCA   = "verify-ca"
	TLSVerifyFull = "verify-full"
)

// TLSSettings are a connection's TLS choices: the mode, the host verify-full
// checks the certificate against, a PEM CA bundle, and a client certificate
// as one PEM holding the certificate and its private key.
type TLSSettings struct {
	Mode              string
	Host              string
	CACertificate     string
	ClientCertificate string
}

// Config is the client tls.Config for the settings, nil when TLS is disabled.
func (s TLSSettings) Config() (*tls.Config, error) {
	switch s.Mode {
	case "", TLSDisable:
		return nil, nil
	case TLSRequire, TLSVerifyCA, TLSVerifyFull:
	default:
		return nil, fmt.Errorf("%w: unsupported TLS mode %q", ErrInvalidInput, s.Mode)
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if s.Mode == TLSRequire {
		cfg.InsecureSkipVerify = true //nolint:gosec // require means encrypt without verifying, as sslmode=require.
	}
	if s.Mode == TLSVerifyFull {
		cfg.ServerName = s.Host
	}
	if s.CACertificate != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(s.CACertificate)) {
			return nil, fmt.Errorf("%w: CA certificate is not valid PEM", ErrInvalidInput)
		}
		cfg.RootCAs = pool
	}
	if s.ClientCertificate != "" {
		cert, err := tls.X509KeyPair([]byte(s.ClientCertificate), []byte(s.ClientCertificate))
		if err != nil {
			return nil, fmt.Errorf("%w: client certificate credential must contain certificate and private key PEM", ErrInvalidInput)
		}
		cfg.Certificates = []tls.Certificate{cert}
	}
	return cfg, nil
}
