package rdp

import (
	"crypto/x509"
	"encoding/binary"
	"errors"
	"net"
	"sync"
)

const (
	tlsRecordHandshake        = 22
	tlsRecordChangeCipherSpec = 20
	tlsHandshakeCertificate   = 11
	tlsHandshakeServerDone    = 14
	maxTLSHandshakeBytes      = 1 << 20
)

var errTLSHandshakeTooLarge = errors.New("rdp tls: server handshake exceeds 1 MiB")

// certGuard inspects the server's TLS certificate as it crosses the wire and
// fails the read before the handshake completes when verify rejects it, so no
// credentials are sent to an untrusted server. grdp performs the TLS handshake
// itself with InsecureSkipVerify and caps it at TLS 1.2, where the server
// Certificate message is still plaintext.
type certGuard struct {
	net.Conn
	verify func(chain []*x509.Certificate) error

	mu        sync.Mutex
	armed     bool
	done      bool
	records   []byte
	handshake []byte
	err       error
}

func newCertGuard(conn net.Conn, verify func([]*x509.Certificate) error) *certGuard {
	return &certGuard{Conn: conn, verify: verify}
}

// Write arms the guard when the client sends its TLS ClientHello; everything
// before that is plaintext X.224 negotiation.
func (g *certGuard) Write(b []byte) (int, error) {
	g.mu.Lock()
	if !g.armed && len(b) >= 3 && b[0] == tlsRecordHandshake && b[1] == 3 {
		g.armed = true
	}
	g.mu.Unlock()
	return g.Conn.Write(b)
}

func (g *certGuard) Read(b []byte) (int, error) {
	g.mu.Lock()
	if g.err != nil {
		err := g.err
		g.mu.Unlock()
		return 0, err
	}
	inspect := g.armed && !g.done
	g.mu.Unlock()

	n, err := g.Conn.Read(b)
	if !inspect || n == 0 {
		return n, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if verr := g.feed(b[:n]); verr != nil {
		g.err = verr
		return 0, verr
	}
	return n, err
}

// Err reports why the guard rejected the server, if it did.
func (g *certGuard) Err() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

func (g *certGuard) feed(p []byte) error {
	g.records = append(g.records, p...)
	for !g.done && len(g.records) >= 5 {
		size := int(binary.BigEndian.Uint16(g.records[3:5]))
		if len(g.records) < 5+size {
			break
		}
		kind, body := g.records[0], g.records[5:5+size]
		switch kind {
		case tlsRecordHandshake:
			g.handshake = append(g.handshake, body...)
			if len(g.handshake) > maxTLSHandshakeBytes {
				return errTLSHandshakeTooLarge
			}
			if err := g.parseHandshake(); err != nil {
				return err
			}
		case tlsRecordChangeCipherSpec:
			g.done = true
		}
		g.records = g.records[5+size:]
	}
	if g.done {
		g.records, g.handshake = nil, nil
	}
	return nil
}

func (g *certGuard) parseHandshake() error {
	for len(g.handshake) >= 4 {
		size := int(g.handshake[1])<<16 | int(g.handshake[2])<<8 | int(g.handshake[3])
		if len(g.handshake) < 4+size {
			return nil
		}
		kind, body := g.handshake[0], g.handshake[4:4+size]
		g.handshake = g.handshake[4+size:]
		switch kind {
		case tlsHandshakeCertificate:
			chain, err := parseCertificateMessage(body)
			if err != nil {
				return err
			}
			g.done = true
			return g.verify(chain)
		case tlsHandshakeServerDone:
			g.done = true
			return errors.New("rdp tls: server sent no certificate")
		}
	}
	return nil
}

func parseCertificateMessage(body []byte) ([]*x509.Certificate, error) {
	if len(body) < 3 {
		return nil, errors.New("rdp tls: truncated certificate message")
	}
	total := int(body[0])<<16 | int(body[1])<<8 | int(body[2])
	list := body[3:]
	if total > len(list) {
		return nil, errors.New("rdp tls: truncated certificate list")
	}
	list = list[:total]
	var chain []*x509.Certificate
	for len(list) >= 3 {
		size := int(list[0])<<16 | int(list[1])<<8 | int(list[2])
		if 3+size > len(list) {
			return nil, errors.New("rdp tls: truncated certificate")
		}
		cert, err := x509.ParseCertificate(list[3 : 3+size])
		if err != nil {
			return nil, err
		}
		chain = append(chain, cert)
		list = list[3+size:]
	}
	if len(chain) == 0 {
		return nil, errors.New("rdp tls: server sent no certificate")
	}
	return chain, nil
}
