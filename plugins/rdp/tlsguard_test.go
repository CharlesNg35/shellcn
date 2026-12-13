package rdp

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	"github.com/x90skysn3k/grdp/core"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func selfSigned(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "rdp-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		DNSNames:     []string{"rdp-test"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}

// chunkedConn splits every write so TLS records reach the guard in fragments.
type chunkedConn struct{ net.Conn }

func (c chunkedConn) Write(p []byte) (int, error) {
	for i := 0; i < len(p); i += 3 {
		if _, err := c.Conn.Write(p[i:min(i+3, len(p))]); err != nil {
			return i, err
		}
	}
	return len(p), nil
}

// handshake runs a TLS 1.2 handshake through a certGuard enforcing policy and
// reports the client's error plus the guard's verdict.
func handshake(t *testing.T, cert tls.Certificate, policy tlsPolicy) (*certGuard, error) {
	t.Helper()
	srv, cli := net.Pipe()
	defer func() { _ = srv.Close(); _ = cli.Close() }()
	go func() {
		s := tls.Server(chunkedConn{srv}, &tls.Config{Certificates: []tls.Certificate{cert}, MaxVersion: tls.VersionTLS12})
		_ = s.Handshake()
		_ = srv.Close()
	}()
	guard := newCertGuard(cli, policy.verifier("rdp-test"))
	c := tls.Client(guard, &tls.Config{InsecureSkipVerify: true, MaxVersion: tls.VersionTLS12}) //nolint:gosec // the guard is the verifier under test
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	err := c.Handshake()
	return guard, err
}

func TestCertGuardTrustsPinnedFingerprint(t *testing.T) {
	cert := selfSigned(t)
	guard, err := handshake(t, cert, tlsPolicy{mode: tlsModePinned, pin: certFingerprint(cert.Leaf)})
	if err != nil || guard.Err() != nil {
		t.Fatalf("handshake = %v, guard = %v; want a trusted handshake", err, guard.Err())
	}
}

func TestCertGuardAcceptsBareHexPin(t *testing.T) {
	cert := selfSigned(t)
	pin := normalizeFingerprint(certFingerprint(cert.Leaf))
	if _, err := handshake(t, cert, tlsPolicy{mode: tlsModePinned, pin: pin}); err != nil {
		t.Fatalf("handshake with bare hex pin: %v", err)
	}
}

func TestCertGuardChallengesUnpinnedCertificate(t *testing.T) {
	cert := selfSigned(t)
	guard, err := handshake(t, cert, tlsPolicy{mode: tlsModePinned})
	if err == nil {
		t.Fatal("handshake succeeded without a pin")
	}
	var untrusted *plugin.UntrustedError
	if !errors.As(guard.Err(), &untrusted) {
		t.Fatalf("guard error = %v, want UntrustedError", guard.Err())
	}
	c := untrusted.Challenge
	if c.Value != certFingerprint(cert.Leaf) || c.Field != fieldTLSFingerprint || c.Mismatch {
		t.Fatalf("challenge = %+v", c)
	}
	if !errors.Is(guard.Err(), plugin.ErrUnauthorized) {
		t.Fatal("untrusted certificate must map to ErrUnauthorized")
	}
}

func TestCertGuardRejectsChangedCertificate(t *testing.T) {
	pinned := selfSigned(t)
	guard, err := handshake(t, selfSigned(t), tlsPolicy{mode: tlsModePinned, pin: certFingerprint(pinned.Leaf)})
	var untrusted *plugin.UntrustedError
	if err == nil || !errors.As(guard.Err(), &untrusted) || !untrusted.Challenge.Mismatch {
		t.Fatalf("handshake = %v, guard = %v; want a mismatch challenge", err, guard.Err())
	}
	if got := untrusted.Challenge.Expected; got != certFingerprint(pinned.Leaf) {
		t.Fatalf("expected = %q, want the pinned fingerprint %q", got, certFingerprint(pinned.Leaf))
	}
}

func TestCertGuardCAModeRejectsSelfSigned(t *testing.T) {
	guard, err := handshake(t, selfSigned(t), tlsPolicy{mode: tlsModeCA})
	if err == nil || !errors.Is(guard.Err(), plugin.ErrUnauthorized) {
		t.Fatalf("handshake = %v, guard = %v; want a CA verification failure", err, guard.Err())
	}
}

func TestCertGuardInsecureAcceptsAnything(t *testing.T) {
	if _, err := handshake(t, selfSigned(t), tlsPolicy{mode: tlsModeInsecure}); err != nil {
		t.Fatalf("insecure handshake: %v", err)
	}
}

// The certificate guard reads the server Certificate in the clear, which only
// TLS 1.2 sends. If grdp ever negotiates TLS 1.3 the guard would see nothing
// and the handshake would complete unverified, so this must fail first.
func TestGRDPNegotiatesAtMostTLS12(t *testing.T) {
	cert := selfSigned(t)
	client, server := net.Pipe()
	defer func() { _ = server.Close() }()
	defer func() { _ = client.Close() }()
	srv := tls.Server(server, &tls.Config{Certificates: []tls.Certificate{cert}, MaxVersion: tls.VersionTLS13})
	done := make(chan error, 1)
	go func() { done <- srv.Handshake() }()

	layer := core.NewSocketLayer(client)
	if err := layer.StartTLS(); err != nil {
		t.Fatalf("grdp StartTLS: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("server handshake: %v", err)
	}
	if v := srv.ConnectionState().Version; v != tls.VersionTLS12 {
		t.Fatalf("grdp negotiated %s; the certificate guard requires TLS 1.2", tls.VersionName(v))
	}
}

func TestParseTLSPolicy(t *testing.T) {
	if p, err := parseTLSPolicy("", ""); err != nil || p.mode != tlsModePinned {
		t.Fatalf("default policy = %+v, %v; want pinned", p, err)
	}
	if _, err := parseTLSPolicy("pinned", "SHA256:nothex"); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("bad pin error = %v", err)
	}
	if _, err := parseTLSPolicy("trust-me", ""); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("bad mode error = %v", err)
	}
}
