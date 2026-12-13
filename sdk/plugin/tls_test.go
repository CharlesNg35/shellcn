package plugin

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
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
	if err != nil || !req.InsecureSkipVerify || req.ServerName != "" {
		t.Errorf("require = %+v, %v", req, err)
	}
	full, err := TLSSettings{Mode: TLSVerifyFull, Host: "db.internal", CACertificate: cert, ClientCertificate: cert + key}.Config()
	if err != nil || full.InsecureSkipVerify || full.ServerName != "db.internal" || full.RootCAs == nil || len(full.Certificates) != 1 {
		t.Errorf("verify-full = %+v, %v", full, err)
	}
	ca, err := TLSSettings{Mode: TLSVerifyCA, Host: "db.internal"}.Config()
	if err != nil || ca.InsecureSkipVerify || ca.ServerName != "" {
		t.Errorf("verify-ca = %+v, %v", ca, err)
	}
	for name, s := range map[string]TLSSettings{
		"unknown mode":         {Mode: "prefer"},
		"bad CA":               {Mode: TLSVerifyCA, CACertificate: "not pem"},
		"cert without its key": {Mode: TLSRequire, ClientCertificate: cert},
	} {
		if _, err := s.Config(); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("%s: %v, want invalid input", name, err)
		}
	}
}
