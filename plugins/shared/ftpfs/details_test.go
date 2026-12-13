package ftpfs

import (
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestDataPortsOutsideThePassiveRangeAreRefused(t *testing.T) {
	opts := Options{PassiveMin: 50000, PassiveMax: 50100}
	for _, ok := range []string{"10.0.0.5:50000", "10.0.0.5:50100", "[::1]:50050"} {
		if err := checkDataPort(ok, opts); err != nil {
			t.Errorf("%s refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"10.0.0.5:22", "10.0.0.5:50101", "10.0.0.5:6379"} {
		err := checkDataPort(bad, opts)
		if !errors.Is(err, plugin.ErrUnavailable) || !strings.Contains(err.Error(), "50000-50100") {
			t.Errorf("%s: err = %v, want a refusal naming the range", bad, err)
		}
	}
	if err := checkDataPort("10.0.0.5:22", Options{}); err != nil {
		t.Errorf("no range allows any port: %v", err)
	}
	if err := checkDataPort("10.0.0.5:22", Options{PassiveMin: 1024}); err == nil {
		t.Error("an open-ended range still bounds its set end")
	}
}

func TestPassiveRangeIsReadAndChecked(t *testing.T) {
	var o Options
	if err := passiveRange(plugin.ConnectConfig{Config: map[string]any{"passive_port_start": 50000, "passive_port_end": 50100}}, &o); err != nil || o.PassiveMin != 50000 || o.PassiveMax != 50100 {
		t.Fatalf("range = %d-%d, %v", o.PassiveMin, o.PassiveMax, err)
	}
	o = Options{}
	if err := passiveRange(plugin.ConnectConfig{Config: map[string]any{"passive_port_start": 50100, "passive_port_end": 50000}}, &o); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("a reversed range = %v", err)
	}
}

func rowsOf(i *connInfo) map[string]string {
	out := map[string]string{}
	for _, s := range i.sections() {
		for _, r := range s.Rows {
			out[s.Title+"/"+r.Label] = r.Value
		}
	}
	return out
}

func TestDetailsDescribeTheConnection(t *testing.T) {
	plain := rowsOf(&connInfo{opts: Options{Host: "ftp.example", Port: 21, TLSMode: TLSNone, DisableEPSV: true}})
	if !strings.HasPrefix(plain["Connection/Encryption"], "None") || plain["Connection/Data connections"] != "Passive (PASV)" || plain["Connection/Server"] != "ftp.example:21" {
		t.Fatalf("plain = %v", plain)
	}

	info := &connInfo{opts: Options{Host: "ftp.example", Port: 21, TLSMode: TLSExplicit, PassiveMin: 50000}}
	cert := &x509.Certificate{
		Subject:  pkix.Name{CommonName: "ftp.example"},
		Issuer:   pkix.Name{CommonName: "Example CA"},
		DNSNames: []string{"ftp.example"},
		NotAfter: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	info.recordTLS(tls.ConnectionState{Version: tls.VersionTLS13, CipherSuite: tls.TLS_AES_128_GCM_SHA256, PeerCertificates: []*x509.Certificate{cert}})
	info.recordTLS(tls.ConnectionState{Version: tls.VersionTLS12})
	got := rowsOf(info)
	want := map[string]string{
		"Connection/Encryption":    "Explicit TLS (AUTH TLS)",
		"Connection/Passive ports": "50000-65535",
		"TLS/Version":              "TLS 1.3",
		"TLS/Cipher suite":         "TLS_AES_128_GCM_SHA256",
		"TLS/Subject":              "CN=ftp.example",
		"TLS/Issuer":               "CN=Example CA",
		"TLS/Valid until":          "2027-01-01T00:00:00Z",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	if !strings.HasPrefix(got["TLS/Certificate check"], "Off") {
		t.Errorf("certificate check = %q", got["TLS/Certificate check"])
	}
}
