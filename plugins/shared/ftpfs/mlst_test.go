package ftpfs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// mlstServer is an FTP server that supports MLST and, like some real ones,
// reports a link to a folder as a folder in MLST and MLSD. Only LIST shows the
// link.
type mlstServer struct {
	ln   net.Listener
	cmds chan string
}

func newMLSTServer(t *testing.T) *mlstServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &mlstServer{ln: ln, cmds: make(chan string, 256)}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	t.Cleanup(func() { _ = ln.Close() })
	return s
}

func (s *mlstServer) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	reply := func(format string, args ...any) { _, _ = fmt.Fprintf(conn, format+"\r\n", args...) }
	reply("220 ready")
	var data net.Listener
	send := func(lines ...string) {
		reply("150 opening")
		if data != nil {
			if dc, err := data.Accept(); err == nil {
				for _, l := range lines {
					_, _ = fmt.Fprintf(dc, "%s\r\n", l)
				}
				_ = dc.Close()
			}
			_ = data.Close()
			data = nil
		}
		reply("226 done")
	}
	closeData := func() {
		if data != nil {
			_ = data.Close()
			data = nil
		}
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		s.cmds <- line
		verb, arg, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "USER":
			reply("331 password")
		case "PASS":
			reply("230 logged in")
		case "FEAT":
			reply("211-Features:\r\n MLST type*;size*;modify*;\r\n EPSV\r\n211 End")
		case "TYPE", "OPTS":
			reply("200 ok")
		case "EPSV":
			data, _ = net.Listen("tcp", "127.0.0.1:0")
			reply("229 Entering Extended Passive Mode (|||%d|)", data.Addr().(*net.TCPAddr).Port)
		case "MLST":
			reply("250-details\r\n type=dir;size=0;modify=20260101000000; %s\r\n250 End", arg)
		case "MLSD":
			send("type=dir;size=0;modify=20260101000000; real", "type=dir;size=0;modify=20260101000000; link")
		case "LIST":
			send("drwxr-xr-x 2 u g 4096 Jan 01 00:00 real", "lrwxrwxrwx 1 u g 4 Jan 01 00:00 link -> real", "lrwxrwxrwx 1 u g 4 Jan 01 00:00 a -> b -> real")
		case "STOR":
			// vsftpd answers 553 when the folder may not take a new file;
			// other servers answer 550.
			closeData()
			if strings.Contains(arg, "/denied/") {
				reply("550 Permission denied.")
			} else {
				reply("553 Could not create file.")
			}
		case "RETR":
			closeData()
			reply("550 Failed to open file.")
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 not implemented")
		}
	}
}

type tcpNet struct{}

func (tcpNet) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (tcpNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

func TestLstatSeesLinksOnServersWhoseMachineListingsFollowThem(t *testing.T) {
	srv := newMLSTServer(t)
	port := srv.ln.Addr().(*net.TCPAddr).Port
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: map[string]any{"host": "127.0.0.1", "port": port, "username": "u", "password": "p"},
		Net:    tcpNet{},
	}, Options{TLSMode: TLSNone})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	fs, _ := sess.(*Session).Filesystem()
	c := fs.(*Client)

	info, err := c.Lstat(context.Background(), "/link")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 || info.IsDir() {
		t.Fatalf("mode = %v: a link MLST reports as a folder must come back as a link", info.Mode())
	}
	folder, err := c.Lstat(context.Background(), "/real")
	if err != nil || !folder.IsDir() {
		t.Fatalf("a real folder stays a folder: %v %v", folder, err)
	}
}

func TestLstatFailsClosedWhenTheListingCannotConfirmAFolder(t *testing.T) {
	srv := newMLSTServer(t)
	port := srv.ln.Addr().(*net.TCPAddr).Port
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: map[string]any{"host": "127.0.0.1", "port": port, "username": "u", "password": "p"},
		Net:    tcpNet{},
	}, Options{TLSMode: TLSNone})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	fs, _ := sess.(*Session).Filesystem()
	c := fs.(*Client)

	info, err := c.Lstat(context.Background(), "/a -> b")
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("a link whose name holds an arrow must still be seen as a link, got %v", info.Mode())
	}
	if _, err := c.Lstat(context.Background(), "/ghost"); err == nil {
		t.Fatal("a folder the listing does not show must not be trusted as a real folder")
	}
}

func TestARefusedUploadIsAPermissionErrorWhileAMissingFileStaysNotFound(t *testing.T) {
	srv := newMLSTServer(t)
	port := srv.ln.Addr().(*net.TCPAddr).Port
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Config: map[string]any{"host": "127.0.0.1", "port": port, "username": "u", "password": "p"},
		Net:    tcpNet{},
	}, Options{TLSMode: TLSNone})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = sess.Close() }()
	fs, _ := sess.(*Session).Filesystem()
	c := fs.(*Client)

	err = c.Write(context.Background(), "/locked/.app.conf.shellcn-tmp", strings.NewReader("x"))
	if !errors.Is(err, plugin.ErrForbidden) || c.MapError(err) != nil {
		t.Fatalf("err = %v, want a permission refusal so a save can fall back to writing in place", err)
	}
	if !strings.Contains(err.Error(), "Could not create file") {
		t.Fatalf("err = %v, want the server's reason", err)
	}
	err = c.Write(context.Background(), "/denied/.app.conf.shellcn-tmp", strings.NewReader("x"))
	if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(err.Error(), "Permission denied") {
		t.Fatalf("a 550 upload = %v, want a permission refusal", err)
	}
	_, err = c.Open(context.Background(), "/gone.txt")
	if !errors.Is(c.MapError(err), plugin.ErrNotFound) {
		t.Fatalf("a missing file = %v, want not found", c.MapError(err))
	}
}
