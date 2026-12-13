package ftpfs

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// connInfo keeps how the session reached the server, for the details view.
type connInfo struct {
	opts Options
	mu   sync.Mutex
	tls  *tls.ConnectionState
}

// recordTLS keeps the first handshake, the control channel's; data channels
// resume that session.
func (i *connInfo) recordTLS(cs tls.ConnectionState) {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.tls == nil {
		i.tls = &cs
	}
}

func (i *connInfo) tlsState() *tls.ConnectionState {
	i.mu.Lock()
	defer i.mu.Unlock()
	return i.tls
}

// Details describes the connection rather than the path: FTP has no per-file
// facts beyond the listing, while how the session is encrypted and how data
// connections are opened is what a client's site info shows.
func (c *Client) Details(context.Context, string) ([]filesystem.DetailSection, error) {
	if c.info == nil {
		return nil, nil
	}
	return c.info.sections(), nil
}

func (i *connInfo) sections() []filesystem.DetailSection {
	var conn filesystem.Rows
	conn.Mono("Server", net.JoinHostPort(i.opts.Host, strconv.Itoa(i.opts.Port)))
	mode := "Passive (EPSV, then PASV)"
	if i.opts.DisableEPSV {
		mode = "Passive (PASV)"
	}
	conn.Add("Data connections", mode)
	if r := portRange(i.opts); r != "" {
		conn.Add("Passive ports", r)
	}
	switch i.opts.TLSMode {
	case TLSNone, "":
		conn.Add("Encryption", "None: the password and files cross the network in clear text")
		return conn.Section("Connection")
	case TLSImplicit:
		conn.Add("Encryption", "Implicit TLS")
	default:
		conn.Add("Encryption", "Explicit TLS (AUTH TLS)")
	}
	sections := conn.Section("Connection")
	state := i.tlsState()
	if state == nil {
		return sections
	}
	var t filesystem.Rows
	t.Add("Version", tls.VersionName(state.Version))
	t.Mono("Cipher suite", tls.CipherSuiteName(state.CipherSuite))
	if i.opts.VerifyTLS {
		t.Add("Certificate check", "Verified against the system roots")
	} else {
		t.Add("Certificate check", "Off: the server's identity is not verified")
	}
	if len(state.PeerCertificates) > 0 {
		certRows(&t, state.PeerCertificates[0])
	}
	return append(sections, t.Section("TLS")...)
}

func certRows(t *filesystem.Rows, cert *x509.Certificate) {
	t.Add("Subject", cert.Subject.String())
	t.Add("Names", strings.Join(cert.DNSNames, ", "))
	t.Add("Issuer", cert.Issuer.String())
	t.Time("Valid from", cert.NotBefore)
	t.Time("Valid until", cert.NotAfter)
}

func portRange(o Options) string {
	if o.PassiveMin == 0 && o.PassiveMax == 0 {
		return ""
	}
	lo, hi := o.PassiveMin, o.PassiveMax
	if lo == 0 {
		lo = 1
	}
	if hi == 0 {
		hi = 65535
	}
	return fmt.Sprintf("%d-%d", lo, hi)
}

// passiveRange reads the allowed data port range.
func passiveRange(cfg plugin.ConnectConfig, opts *Options) error {
	if v, ok := cfg.Int("passive_port_start"); ok {
		opts.PassiveMin = v
	}
	if v, ok := cfg.Int("passive_port_end"); ok {
		opts.PassiveMax = v
	}
	for _, p := range []int{opts.PassiveMin, opts.PassiveMax} {
		if p < 0 || p > 65535 {
			return fmt.Errorf("%w: passive ports must be between 1 and 65535", plugin.ErrInvalidInput)
		}
	}
	if opts.PassiveMin > 0 && opts.PassiveMax > 0 && opts.PassiveMin > opts.PassiveMax {
		return fmt.Errorf("%w: the passive port range starts after it ends", plugin.ErrInvalidInput)
	}
	return nil
}

// checkDataPort refuses a data connection to a port outside the allowed
// passive range, so the range is an egress allow-list the server cannot widen.
func checkDataPort(address string, opts Options) error {
	if opts.PassiveMin == 0 && opts.PassiveMax == 0 {
		return nil
	}
	_, raw, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(raw)
	if err != nil {
		return fmt.Errorf("%w: bad data port %q", plugin.ErrUnavailable, raw)
	}
	if (opts.PassiveMin > 0 && port < opts.PassiveMin) || (opts.PassiveMax > 0 && port > opts.PassiveMax) {
		return fmt.Errorf("%w: the server offered data port %d, outside the allowed passive range %s", plugin.ErrUnavailable, port, portRange(opts))
	}
	return nil
}

var _ filesystem.Detailer = (*Client)(nil)
