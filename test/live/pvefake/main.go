// Command pvefake serves the fake Proxmox VE API over HTTPS for the live e2e
// harness (compose profile "proxmox"). It never talks to a real host.
package main

import (
	"flag"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"os/signal"
	"syscall"

	"github.com/charlesng35/shellcn/plugins/proxmox/pvefake"
)

func main() {
	addr := flag.String("addr", ":8006", "listen address")
	flag.Parse()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	// httptest's self-signed certificate is all a fake needs; connections to
	// it turn TLS verification off, as they do for a default PVE install.
	srv := httptest.NewUnstartedServer(pvefake.New())
	srv.Listener = ln
	srv.StartTLS()
	log.Printf("pvefake listening on %s", ln.Addr())

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	srv.Close()
}
