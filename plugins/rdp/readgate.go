package rdp

import (
	"net"
	"sync"
)

// readGate holds reads until opened. grdp starts reading the socket as soon as
// its transport is built, before the layers above have subscribed, and an event
// emitted with no listener is lost: a server that answers or hangs up quickly
// would then leave the login waiting for its timeout.
type readGate struct {
	net.Conn
	opened chan struct{}
	once   sync.Once
}

func newReadGate(conn net.Conn) *readGate {
	return &readGate{Conn: conn, opened: make(chan struct{})}
}

func (g *readGate) open() { g.once.Do(func() { close(g.opened) }) }

func (g *readGate) Read(b []byte) (int, error) {
	<-g.opened
	return g.Conn.Read(b)
}

func (g *readGate) Close() error {
	g.open()
	return g.Conn.Close()
}
