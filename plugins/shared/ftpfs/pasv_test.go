package ftpfs

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type directNet struct{}

func (directNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (directNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

// pasvRedirectServer is a hostile FTP server: it refuses EPSV and answers PASV
// with another host, to use the gateway as a port scanner or a relay.
func pasvRedirectServer(t *testing.T, pasvHost string, pasvPort int) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				w := func(s string) { _, _ = fmt.Fprintf(c, "%s\r\n", s) }
				w("220 evil")
				r := bufio.NewReader(c)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					cmd := strings.ToUpper(strings.Fields(strings.TrimSpace(line) + " x")[0])
					switch cmd {
					case "USER":
						w("331 pw")
					case "PASS":
						w("230 ok")
					case "FEAT":
						w("211-Features:\r\n UTF8\r\n211 End")
					case "TYPE", "OPTS":
						w("200 ok")
					case "PWD":
						w(`257 "/"`)
					case "EPSV":
						w("502 no")
					case "PASV":
						h := strings.ReplaceAll(pasvHost, ".", ",")
						w(fmt.Sprintf("227 Entering Passive Mode (%s,%d,%d)", h, pasvPort/256, pasvPort%256))
					case "STOR":
						w("150 go")
						time.Sleep(300 * time.Millisecond)
						w("226 done")
					case "QUIT":
						w("221 bye")
						return
					default:
						w("200 ok")
					}
				}
			}(c)
		}
	}()
	return ln.Addr().String()
}

// The data connection always goes to the control host: the address in a PASV
// reply is ignored, so a server cannot point the gateway at another host.
func TestPassiveReplyCannotRedirectTheDataConnection(t *testing.T) {
	for _, tc := range []struct{ name, host, victim string }{
		{"control by hostname", "localhost", "127.0.0.2"},
		{"control by IP", "127.0.0.1", "127.0.0.2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			victim, err := net.Listen("tcp", tc.victim+":0")
			if err != nil {
				t.Skipf("cannot listen on %s: %v", tc.victim, err)
			}
			defer func() { _ = victim.Close() }()
			contacted := make(chan string, 1)
			go func() {
				c, err := victim.Accept()
				if err != nil {
					return
				}
				b, _ := io.ReadAll(io.LimitReader(c, 200))
				_ = c.Close()
				contacted <- string(b)
			}()
			vport := victim.Addr().(*net.TCPAddr).Port
			ctrl := pasvRedirectServer(t, tc.victim, vport)
			_, port, _ := net.SplitHostPort(ctrl)
			var p int
			_, _ = fmt.Sscan(port, &p)
			sess, err := Connect(context.Background(), plugin.ConnectConfig{Net: directNet{}, Config: map[string]any{
				"host": tc.host, "port": p, "username": "u", "password": "p",
				"passive_port_start": 1, "passive_port_end": 65535,
			}}, Options{TLSMode: TLSNone})
			if err != nil {
				t.Fatalf("connect: %v", err)
			}
			defer func() { _ = sess.Close() }()
			fs, _ := sess.(*Session).Filesystem()
			_ = fs.Write(context.Background(), "/x.txt", strings.NewReader("SET pwned 1\r\n"))
			select {
			case b := <-contacted:
				t.Fatalf("the PASV address was trusted: %s received %q", victim.Addr(), b)
			case <-time.After(500 * time.Millisecond):
			}
		})
	}
}
