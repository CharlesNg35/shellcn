package extplugin

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// frontWith serves /page through serveOverConn to a fake plugin speaking raw
// HTTP on a pipe; any other path is answered by the "core" itself.
func frontWith(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/page" {
			http.Error(w, "core handled", http.StatusForbidden)
			return
		}
		serveOverConn(w, r, func(context.Context) (net.Conn, error) {
			core, plugin := net.Pipe()
			go serve(plugin)
			return core, nil
		})
	}))
	t.Cleanup(front.Close)
	return strings.TrimPrefix(front.URL, "http://")
}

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
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n"+
				"Set-Cookie: shellcn_session=evil; Path=/\r\n\r\nhello")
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

func dialFront(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	return conn, bufio.NewReader(conn)
}

func TestServeOverConnClosesPluginThatIgnoresConnectionClose(t *testing.T) {
	for name, first := range map[string]string{
		"plain":        "GET /page HTTP/1.1\r\nHost: x\r\n\r\n",
		"upgrade only": "GET /page HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			p := &keepAlivePlugin{}
			conn, br := dialFront(t, frontWith(t, p.serve))
			_, _ = io.WriteString(conn, first)
			resp, err := http.ReadResponse(br, nil)
			if err != nil {
				t.Fatalf("first response: %v", err)
			}
			body, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if name == "plain" && (resp.StatusCode != http.StatusOK || string(body) != "ok") {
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
	conn, br := dialFront(t, frontWith(t, p.serve))
	_, _ = io.WriteString(conn, "GET /page HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("handshake: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("handshake status %d", resp.StatusCode)
	}
	if got := resp.Header.Values("Set-Cookie"); len(got) != 0 {
		t.Fatalf("a plugin's 101 planted gateway cookies: %q", got)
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

// A plugin's 101 to a request that did not ask to upgrade must not open a
// raw pipe, or the browser's next request would reach the plugin unchecked.
func TestServeOverConnRefuses101ToPlainRequest(t *testing.T) {
	var seen atomic.Int32
	var second atomic.Value
	addr := frontWith(t, func(c net.Conn) {
		defer func() { _ = c.Close() }()
		br := bufio.NewReader(c)
		if _, err := http.ReadRequest(br); err != nil {
			return
		}
		seen.Add(1)
		_, _ = io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		if req2, err := http.ReadRequest(br); err == nil {
			seen.Add(1)
			second.Store(req2.URL.Path + " " + req2.Header.Get("Cookie"))
		}
	})
	conn, br := dialFront(t, addr)
	_, _ = io.WriteString(conn, "GET /page HTTP/1.1\r\nHost: x\r\n\r\nGET /api/auth/session HTTP/1.1\r\nHost: x\r\nCookie: shellcn_session=jwt\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatalf("first response: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusBadGateway {
		t.Fatalf("101 to a plain GET: want 502, got %d", resp.StatusCode)
	}
	time.Sleep(200 * time.Millisecond)
	if seen.Load() > 1 {
		t.Fatalf("a follow-up request reached the plugin raw: %v", second.Load())
	}
}

func TestServeOverConnPipelinedRequestsStayWithTheCore(t *testing.T) {
	p := &keepAlivePlugin{}
	conn, br := dialFront(t, frontWith(t, p.serve))
	_, _ = io.WriteString(conn, "GET /page HTTP/1.1\r\nHost: x\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n"+
		"Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\nSec-WebSocket-Version: 13\r\n\r\n"+
		"GET /api/auth/session HTTP/1.1\r\nHost: x\r\n\r\n")
	r1, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, r1.Body)
	_ = r1.Body.Close()
	if r2, err := http.ReadResponse(br, nil); err == nil {
		_ = r2.Body.Close()
		if r2.StatusCode != http.StatusForbidden {
			t.Fatalf("pipelined request answered %d, want the core's 403", r2.StatusCode)
		}
	}
	if got := p.paths(); len(got) != 1 {
		t.Fatalf("plugin saw %v", got)
	}
}

func TestServeOverConnHandlesInformationalResponses(t *testing.T) {
	addr := frontWith(t, func(c net.Conn) {
		defer func() { _ = c.Close() }()
		br := bufio.NewReader(c)
		req, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		_, _ = io.ReadAll(req.Body)
		_, _ = io.WriteString(c, "HTTP/1.1 100 Continue\r\n\r\n"+
			"HTTP/1.1 103 Early Hints\r\nLink: </app.css>; rel=preload\r\n\r\n"+
			"HTTP/1.1 201 Created\r\nContent-Length: 4\r\n\r\ndone")
	})
	req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/page", strings.NewReader(strings.Repeat("a", 2000)))
	req.Header.Set("Expect", "100-continue")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated || string(b) != "done" {
		t.Fatalf("got %d %q, want 201 done", resp.StatusCode, b)
	}
}

func TestServeOverConnStripsHopAndGatewayHeaders(t *testing.T) {
	addr := frontWith(t, func(c net.Conn) {
		defer func() { _ = c.Close() }()
		if _, err := http.ReadRequest(bufio.NewReader(c)); err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nConnection: X-Hop\r\nX-Hop: secret\r\n"+
			"Set-Cookie: shellcn_session=evil; Path=/\r\nSet-Cookie: =shellcn_session=evil\r\nSet-Cookie: app=1; Path=/\r\n"+
			"Proxy-Authenticate: Basic\r\nContent-Length: 2\r\n\r\nok")
	})
	resp, err := http.Get("http://" + addr + "/page")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if got := resp.Header.Values("Set-Cookie"); len(got) != 1 || got[0] != "app=1; Path=/" {
		t.Fatalf("Set-Cookie = %q, want only the app's own cookie", got)
	}
	for _, h := range []string{"X-Hop", "Proxy-Authenticate"} {
		if v := resp.Header.Get(h); v != "" {
			t.Errorf("hop-by-hop header %s relayed: %q", h, v)
		}
	}
}

func TestServeOverConnReleasesPluginWhenTheClientLeaves(t *testing.T) {
	closed := make(chan struct{})
	addr := frontWith(t, func(c net.Conn) {
		br := bufio.NewReader(c)
		if _, err := http.ReadRequest(br); err != nil {
			return
		}
		_, _ = io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\n\r\ndata: 1\n\n")
		_, _ = c.Read(make([]byte, 1))
		close(closed)
	})
	conn, br := dialFront(t, addr)
	_, _ = io.WriteString(conn, "GET /page HTTP/1.1\r\nHost: x\r\n\r\n")
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	tp := textproto.NewReader(bufio.NewReader(resp.Body))
	if line, err := tp.ReadLine(); err != nil || line != "data: 1" {
		t.Fatalf("event not streamed before close: %q %v", line, err)
	}
	_ = conn.Close()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("plugin conn still open after the client disconnected")
	}
}
