package pvefake

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

const nodeSocket = "/api2/json/nodes/pve/vncwebsocket"

// dialTerm opens the node's vncwebsocket and returns the handshake status.
func dialTerm(t *testing.T, srv *httptest.Server, query string) (*websocket.Conn, int, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + nodeSocket + query
	c, resp, err := websocket.Dial(ctx, url, &websocket.DialOptions{Subprotocols: []string{"binary"}})
	status := 0
	if resp != nil {
		status = resp.StatusCode
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
	}
	return c, status, err
}

func validQuery() string { return "?port=5900&vncticket=" + TermTicket }

func TestTermproxyReportsPortAsNumber(t *testing.T) {
	rec := httptest.NewRecorder()
	New().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api2/json/nodes/pve/termproxy", nil))
	var body struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if port, ok := body.Data["port"].(float64); !ok || port != TermPort {
		t.Fatalf("port = %#v, want the number %d", body.Data["port"], TermPort)
	}
}

func TestTermSocketRequiresThePort(t *testing.T) {
	srv := httptest.NewServer(New())
	defer srv.Close()
	for _, q := range []string{"?vncticket=" + TermTicket, "?port=5901&vncticket=" + TermTicket} {
		_, status, err := dialTerm(t, srv, q)
		if err == nil || status != http.StatusBadRequest {
			t.Fatalf("query %q: err=%v status=%d, want 400", q, err, status)
		}
	}
}

func TestTermAuthWaitsForTheNewline(t *testing.T) {
	srv := httptest.NewServer(New())
	defer srv.Close()
	c, _, err := dialTerm(t, srv, validQuery())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, []byte("root@pam:"+TermTicket)); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, msg, err := c.Read(ctx); err == nil {
		t.Fatalf("answered %q to an auth line without a newline", msg)
	}
}

func TestTermFramesFollowLengthsAcrossMessages(t *testing.T) {
	srv := httptest.NewServer(New())
	defer srv.Close()
	c, _, err := dialTerm(t, srv, validQuery())
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	send := func(s string) {
		t.Helper()
		if err := c.Write(ctx, websocket.MessageBinary, []byte(s)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	var out strings.Builder
	waitFor := func(want string) {
		t.Helper()
		for !strings.Contains(out.String(), want) {
			_, msg, err := c.Read(ctx)
			if err != nil {
				t.Fatalf("no %q; output %q: %v", want, out.String(), err)
			}
			out.Write(msg)
		}
	}

	send("root@pam:" + TermTicket + "\n")
	waitFor("OK" + "root@pve:~# ")

	// "echo é\r" is 8 bytes; the frame splits inside the multibyte rune, and
	// the second message carries its tail plus a resize and another frame.
	send("0:8:echo \xc3")
	send("\xa9\r1:100:30:0:10:stty size\r")
	waitFor("echo é\r\né\r\n")
	waitFor("stty size\r\n30 100\r\n")
}
