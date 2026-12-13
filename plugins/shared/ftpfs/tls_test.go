package ftpfs

import (
	"bufio"
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientTLSConfigResumesSessionOnDataConnections(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	cfg := clientTLSConfig(Options{Host: "127.0.0.1", TLSMode: TLSExplicit}, &connInfo{})
	addr := srv.Listener.Addr().String()

	control, err := tls.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatalf("control handshake: %v", err)
	}
	defer func() { _ = control.Close() }()
	// Reading lets the client process the server's post-handshake session ticket.
	if _, err := control.Write([]byte("GET / HTTP/1.1\r\nHost: x\r\n\r\n")); err != nil {
		t.Fatalf("control write: %v", err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(control), nil)
	if err != nil {
		t.Fatalf("control read: %v", err)
	}
	_ = resp.Body.Close()

	data, err := tls.Dial("tcp", addr, cfg)
	if err != nil {
		t.Fatalf("data handshake: %v", err)
	}
	defer func() { _ = data.Close() }()
	if !data.ConnectionState().DidResume {
		t.Fatal("data connection did not resume the control TLS session")
	}
}

func TestClientTLSConfigNoneWithoutTLS(t *testing.T) {
	if cfg := clientTLSConfig(Options{TLSMode: TLSNone}, &connInfo{}); cfg != nil {
		t.Fatalf("plain FTP got a TLS config: %+v", cfg)
	}
}
