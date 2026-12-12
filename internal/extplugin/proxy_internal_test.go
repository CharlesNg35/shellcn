package extplugin

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// keepAlivePlugin answers every request on its conn and never honours
// Connection: close, like a careless third-party plugin.
type keepAlivePlugin struct {
	mu   sync.Mutex
	seen []string
	// upgrade answers the first request with 101 and then echoes bytes.
	upgrade bool
}

func (p *keepAlivePlugin) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	br := bufio.NewReader(conn)
	for {
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		p.mu.Lock()
		p.seen = append(p.seen, req.URL.Path)
		p.mu.Unlock()
		if p.upgrade {
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\nhello")
			_, _ = io.Copy(conn, br)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: keep-alive\r\n\r\nok")
	}
}

func (p *keepAlivePlugin) paths() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.seen...)
}

func frontFor(t *testing.T, p *keepAlivePlugin) string {
	t.Helper()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.Error(w, "core handled", http.StatusForbidden)
			return
		}
		core, plugin := net.Pipe()
		go p.serve(plugin)
		serveOverConn(w, r, core)
	}))
	t.Cleanup(front.Close)
	return strings.TrimPrefix(front.URL, "http://")
}

func TestServeOverConnClosesPluginThatIgnoresConnectionClose(t *testing.T) {
	for name, first := range map[string]string{
		"plain":        "GET /page HTTP/1.1\r\nHost: x\r\n\r\n",
		"upgrade only": "GET /page HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := &keepAlivePlugin{}
			conn, err := net.Dial("tcp", frontFor(t, p))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = conn.Close() }()
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			br := bufio.NewReader(conn)
			_, _ = io.WriteString(conn, first)
			resp, err := http.ReadResponse(br, nil)
			if err != nil {
				t.Fatalf("first response: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK || string(body) != "ok" {
				t.Fatalf("first response: %d %q", resp.StatusCode, body)
			}

			_, _ = io.WriteString(conn, "GET /api/auth/session HTTP/1.1\r\nHost: x\r\nCookie: shellcn_session=jwt\r\n\r\n")
			if resp, err := http.ReadResponse(br, nil); err == nil {
				_ = resp.Body.Close()
				if resp.StatusCode != http.StatusForbidden {
					t.Fatalf("second request answered %d, want the core's 403", resp.StatusCode)
				}
			}
			if got := p.paths(); len(got) != 1 {
				t.Fatalf("plugin saw %v, want only /page", got)
			}
		})
	}
}

func TestServeOverConnPipesARealUpgrade(t *testing.T) {
	p := &keepAlivePlugin{upgrade: true}
	conn, err := net.Dial("tcp", frontFor(t, p))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	br := bufio.NewReader(conn)
	_, _ = io.WriteString(conn, "GET /page HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake status %d", resp.StatusCode)
	}
	greeting := make([]byte, 5)
	if _, err := io.ReadFull(br, greeting); err != nil || string(greeting) != "hello" {
		t.Fatalf("bytes sent with the 101 were lost: %q %v", greeting, err)
	}
	_, _ = io.WriteString(conn, "ping")
	echo := make([]byte, 4)
	if _, err := io.ReadFull(br, echo); err != nil || string(echo) != "ping" {
		t.Fatalf("upgraded pipe: %q %v", echo, err)
	}
}
