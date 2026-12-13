package proxmox

import (
	"context"
	"encoding/binary"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/plugins/proxmox/pvefake"
)

func TestTheFakeServesAVMConsoleOnItsVNCTicket(t *testing.T) {
	fake := pvefake.New()
	srv := httptest.NewTLSServer(fake)
	t.Cleanup(srv.Close)
	host, port := splitHostPort(t, srv.URL)
	sess := dialSession(t, host, port)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	ch, err := sess.openVMConsole(ctx, "pve", "100")
	if err != nil {
		t.Fatalf("open console: %v", err)
	}
	defer func() { _ = ch.Close() }()
	init := ch.(interface{ ServerInit() []byte }).ServerInit()
	if w, h := binary.BigEndian.Uint16(init[0:]), binary.BigEndian.Uint16(init[2:]); w != 1024 || h != 640 {
		t.Fatalf("console is %dx%d, want 1024x640", w, h)
	}
	// A full update of the first row comes back once the client asks.
	req := []byte{3, 0, 0, 0, 0, 0, 4, 0, 0, 1}
	if _, err := ch.Write(req); err != nil {
		t.Fatalf("update request: %v", err)
	}
	head := make([]byte, 4)
	if _, err := readFull(ch, head); err != nil || head[0] != 0 {
		t.Fatalf("framebuffer update header = %v, %v", head, err)
	}

	if _, err := sess.openVMConsole(ctx, "pve", "9000"); err == nil || !strings.Contains(err.Error(), "vnc proxy") {
		t.Fatalf("console of a stopped template = %v, want the proxy refused", err)
	}
}

func readFull(r interface{ Read([]byte) (int, error) }, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := r.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}
