package rdp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/x90skysn3k/grdp/protocol/nla"
)

// x224ConfirmHybrid answers the connection request by selecting NLA (HYBRID).
var x224ConfirmHybrid = []byte{3, 0, 0, 19, 14, 0xd0, 0, 0, 0x12, 0x34, 0, 2, 0, 8, 0, 2, 0, 0, 0}

func selfSignedTLS(t *testing.T) *tls.Config {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "fake-rdp"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
}

// nlaServerUntilCredentials runs the server side of NLA up to the client's
// authenticate message, then hands the connection to end.
func nlaServerUntilCredentials(t *testing.T, end func(raw net.Conn, sec *tls.Conn)) string {
	cfg := selfSignedTLS(t)
	return fakeRDPServer(t, func(raw net.Conn) {
		defer func() { _ = raw.Close() }()
		buf := make([]byte, 8192)
		if _, err := raw.Read(buf); err != nil {
			return
		}
		if _, err := raw.Write(x224ConfirmHybrid); err != nil {
			return
		}
		sec := tls.Server(raw, cfg)
		if _, err := sec.Read(buf); err != nil { // NTLM negotiate
			return
		}
		challenge := nla.NewChallengeMessage()
		challenge.TargetNameBufferOffset = 48
		challenge.TargetInfoBufferOffset = 48
		if _, err := sec.Write(nla.EncodeDERTRequest(6, []nla.Message{challenge}, nil, nil, nil)); err != nil {
			return
		}
		if _, err := sec.Read(buf); err != nil { // NTLM authenticate with the credentials
			return
		}
		end(raw, sec)
	})
}

func TestDialRDPServerClosingAfterCredentialsReportsSignIn(t *testing.T) {
	addr := nlaServerUntilCredentials(t, func(_ net.Conn, sec *tls.Conn) { _ = sec.Close() })
	_, err := dialRDP(context.Background(), testOptions(addr), rdpHandlers{})
	if !errors.Is(err, plugin.ErrUnauthorized) || !strings.Contains(err.Error(), "the credentials may be wrong") {
		t.Fatalf("error = %v, want the sign-in close reported as possibly wrong credentials", err)
	}
}

func TestDialRDPConnectionResetAfterCredentialsIsANetworkFailure(t *testing.T) {
	addr := nlaServerUntilCredentials(t, func(raw net.Conn, _ *tls.Conn) {
		_ = raw.(*net.TCPConn).SetLinger(0)
	})
	_, err := dialRDP(context.Background(), testOptions(addr), rdpHandlers{})
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("error = %v, want a network failure for a reset", err)
	}
}
