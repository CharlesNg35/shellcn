package proxmox

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/proxmox/pvefake"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// termReader collects a terminal channel's output so a test can wait for text.
type termReader struct {
	out chan string
	buf strings.Builder
}

func readTerm(ch plugin.Channel) *termReader {
	r := &termReader{out: make(chan string, 64)}
	go func() {
		defer close(r.out)
		p := make([]byte, 4096)
		for {
			n, err := ch.Read(p)
			if n > 0 {
				r.out <- string(p[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	return r
}

func (r *termReader) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !strings.Contains(r.buf.String(), want) {
		select {
		case s, ok := <-r.out:
			if !ok {
				t.Fatalf("terminal closed before %q; output so far %q", want, r.buf.String())
			}
			r.buf.WriteString(s)
		case <-deadline:
			t.Fatalf("no %q within 5s; output so far %q", want, r.buf.String())
		}
	}
}

func TestNodeShellOverTermproxyEchoesRunsAndResizes(t *testing.T) {
	srv := httptest.NewTLSServer(pvefake.New())
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	ch, err := sess.openTerminal(context.Background(), map[string]string{"kind": "node", "node": "pve"})
	if err != nil {
		t.Fatalf("open node shell: %v", err)
	}
	defer func() { _ = ch.Close() }()
	out := readTerm(ch)
	out.waitFor(t, "root@pve:~# ")

	resizer, ok := ch.(interface{ Resize(cols, rows int) error })
	if !ok {
		t.Fatal("terminal channel does not resize")
	}
	if err := resizer.Resize(132, 41); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if _, err := ch.Write([]byte("stty size\r")); err != nil {
		t.Fatalf("write: %v", err)
	}
	out.waitFor(t, "stty size\r\n41 132\r\n")

	if _, err := ch.Write([]byte("hostname\r")); err != nil {
		t.Fatalf("write: %v", err)
	}
	out.waitFor(t, "hostname\r\npve\r\n")
}

func TestStoppedContainerConsoleIsUnavailable(t *testing.T) {
	srv := httptest.NewTLSServer(pvefake.New())
	defer srv.Close()
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)

	_, err := sess.openTerminal(context.Background(), map[string]string{"kind": "lxc", "node": "pve", "vmid": "200"})
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("stopped CT console err = %v, want unavailable", err)
	}
}
