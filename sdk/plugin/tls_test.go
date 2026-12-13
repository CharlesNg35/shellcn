package plugin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"
)

func testPEM(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "db.internal"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
}

func TestTLSSettingsConfig(t *testing.T) {
	cert, key := testPEM(t)
	for _, mode := range []string{"", TLSDisable} {
		if cfg, err := (TLSSettings{Mode: mode, CACertificate: "junk"}).Config(); cfg != nil || err != nil {
			t.Errorf("mode %q = %v, %v; want no TLS", mode, cfg, err)
		}
	}
	req, err := TLSSettings{Mode: TLSRequire, Host: "db"}.Config()
	if err != nil || !req.InsecureSkipVerify || req.ServerName != "db" {
		t.Errorf("require = %+v, %v; want SNI db without verifying", req, err)
	}
	ca, err := TLSSettings{Mode: TLSVerifyCA, Host: "db", CACertificate: cert}.Config()
	if err != nil || ca.ServerName != "db" || ca.VerifyConnection == nil {
		t.Errorf("verify-ca = %+v, %v; want SNI db and the chain check", ca, err)
	}
	multi, err := TLSSettings{Mode: TLSVerifyFull, MultiHost: true, CACertificate: cert}.Config()
	if err != nil || multi.InsecureSkipVerify || multi.ServerName != "" {
		t.Errorf("multi-host verify-full = %+v, %v; want the server name left to each dial", multi, err)
	}
	one, err := TLSSettings{Mode: TLSVerifyFull, MultiHost: true, CACertificate: cert}.ConfigFor("n2.cluster")
	if err != nil || one.InsecureSkipVerify || one.ServerName != "n2.cluster" {
		t.Errorf("ConfigFor = %+v, %v", one, err)
	}
	full, err := TLSSettings{Mode: TLSVerifyFull, Host: "db.internal", CACertificate: cert, ClientCertificate: cert + key}.Config()
	if err != nil || full.InsecureSkipVerify || full.ServerName != "db.internal" || full.RootCAs == nil || len(full.Certificates) != 1 {
		t.Errorf("verify-full = %+v, %v", full, err)
	}
	for name, s := range map[string]TLSSettings{
		"unknown mode":         {Mode: "prefer"},
		"bad CA":               {Mode: TLSVerifyCA, CACertificate: "not pem"},
		"cert without its key": {Mode: TLSRequire, ClientCertificate: cert},
		"verify-full no host":  {Mode: TLSVerifyFull, CACertificate: cert},
	} {
		if _, err := s.Config(); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}

// testServerChain issues a CA and a server certificate for db.internal signed
// by it, so each mode can be checked against a real handshake.
func testServerChain(t *testing.T) (caPEM string, server tls.Certificate) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(10), Subject: pkix.Name{CommonName: "test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(11), Subject: pkix.Name{CommonName: "db.internal"}, DNSNames: []string{"db.internal"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, caCert, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})),
		tls.Certificate{Certificate: [][]byte{leafDER}, PrivateKey: leafKey}
}

func handshake(t *testing.T, s TLSSettings, server tls.Certificate) error {
	t.Helper()
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{server}, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		_ = c.SetDeadline(time.Now().Add(5 * time.Second))
		_ = c.(*tls.Conn).Handshake()
		_ = c.Close()
	}()
	conn, err := net.DialTimeout("tcp", ln.Addr().String(), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return tls.Client(conn, cfg).Handshake()
}

// The modes follow libpq: verify-ca checks the chain but not the name, require
// with a CA is verify-ca, verify-full checks both.
func TestTLSModesMatchLibpq(t *testing.T) {
	caPEM, server := testServerChain(t)
	otherCA, _ := testServerChain(t)
	cases := []struct {
		name string
		s    TLSSettings
		ok   bool
	}{
		{"require encrypts without a CA", TLSSettings{Mode: TLSRequire}, true},
		{"require with the CA verifies the chain", TLSSettings{Mode: TLSRequire, CACertificate: caPEM}, true},
		{"require with another CA refuses", TLSSettings{Mode: TLSRequire, CACertificate: otherCA}, false},
		{"verify-ca ignores the host name", TLSSettings{Mode: TLSVerifyCA, Host: "10.0.0.5", CACertificate: caPEM}, true},
		{"verify-ca refuses another CA", TLSSettings{Mode: TLSVerifyCA, CACertificate: otherCA}, false},
		{"verify-ca without a CA uses the system pool", TLSSettings{Mode: TLSVerifyCA}, false},
		{"verify-full accepts the named host", TLSSettings{Mode: TLSVerifyFull, Host: "db.internal", CACertificate: caPEM}, true},
		{"verify-full refuses another host", TLSSettings{Mode: TLSVerifyFull, Host: "other.internal", CACertificate: caPEM}, false},
		{"verify-full refuses another CA", TLSSettings{Mode: TLSVerifyFull, Host: "db.internal", CACertificate: otherCA}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := handshake(t, tc.s, server)
			if (err == nil) != tc.ok {
				t.Fatalf("handshake err = %v, want ok=%v", err, tc.ok)
			}
		})
	}
}
