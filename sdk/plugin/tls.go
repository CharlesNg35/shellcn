package plugin

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
)

// TLS modes, with libpq sslmode meaning:
//   - require encrypts without verifying the server, unless a CA certificate is
//     given, which makes it verify-ca as libpq does with a root certificate;
//   - verify-ca verifies the certificate chain against the CA (the system pool
//     when none is given) but not the host name;
//   - verify-full verifies the chain and that the certificate names Host.
//
// Every mode sends Host as the server name (SNI); only verify-full checks the
// certificate against it.
const (
	TLSDisable    = "disable"
	TLSRequire    = "require"
	TLSVerifyCA   = "verify-ca"
	TLSVerifyFull = "verify-full"
)

// TLSSettings are a connection's TLS choices: the mode, the host verify-full
// checks the certificate against, a PEM CA bundle, and a client certificate
// as one PEM holding the certificate and its private key.
//
// A client that dials several servers (a cluster's seed list) sets MultiHost
// and leaves Host blank: the server name stays empty for the client to set
// per dialled host, as tls.Dial and most cluster drivers do, or the plugin
// calls ConfigFor(host) for each dial. Go refuses a verifying handshake with
// no server name, so verify-full never passes unchecked.
type TLSSettings struct {
	Mode              string
	Host              string
	MultiHost         bool
	CACertificate     string
	ClientCertificate string
}

// ConfigFor is Config for one dialled host of a MultiHost client. Pass the
// host name or IP alone, not host:port: verify-full checks the certificate
// against the string as given, so "db:5432" fails closed.
func (s TLSSettings) ConfigFor(host string) (*tls.Config, error) {
	s.Host, s.MultiHost = host, false
	return s.Config()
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
	if s.CACertificate != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(s.CACertificate)) {
			return nil, fmt.Errorf("%w: CA certificate is not valid PEM", ErrInvalidInput)
		}
		cfg.RootCAs = pool
	}
	cfg.ServerName = s.Host
	switch {
	case s.Mode == TLSVerifyFull:
		if s.Host == "" && !s.MultiHost {
			return nil, fmt.Errorf("%w: verify-full needs the server host name to check", ErrInvalidInput)
		}
	case s.Mode == TLSVerifyCA || cfg.RootCAs != nil:
		// Go verifies the host name with the chain; verify-ca checks the chain
		// alone, so the built-in check is replaced, not skipped.
		cfg.InsecureSkipVerify = true //nolint:gosec // VerifyConnection verifies the chain.
		cfg.VerifyConnection = verifyChain(cfg.RootCAs)
	default:
		cfg.InsecureSkipVerify = true //nolint:gosec // require without a CA encrypts without verifying, as sslmode=require.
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

// verifyChain checks the server's chain against roots (the system pool when
// nil) without checking the host name.
func verifyChain(roots *x509.CertPool) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("tls: server sent no certificate")
		}
		intermediates := x509.NewCertPool()
		for _, c := range cs.PeerCertificates[1:] {
			intermediates.AddCert(c)
		}
		_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{
			Roots:         roots,
			Intermediates: intermediates,
			KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		})
		return err
	}
}
