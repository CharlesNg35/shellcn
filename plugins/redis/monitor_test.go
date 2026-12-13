package redis

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestSplitMonitorTimeUsesServerEpoch(t *testing.T) {
	fallback := time.Unix(1, 0)
	at, text := splitMonitorTime(`1700000000.123456 [0 127.0.0.1:5000] "GET" "k"`, fallback)
	if !at.Equal(time.Unix(1700000000, 123456000)) {
		t.Fatalf("time = %v", at)
	}
	if text != `[0 127.0.0.1:5000] "GET" "k"` {
		t.Fatalf("text = %q", text)
	}
	for _, line := range []string{"OK", "not-a-time [0 x] GET", "-5 x"} {
		at, text := splitMonitorTime(line, fallback)
		if !at.Equal(fallback) || text != line {
			t.Fatalf("%q: got %v %q", line, at, text)
		}
	}
}

func TestMonitorQueueDropsAndCountsOverflow(t *testing.T) {
	q := newMonitorQueue(3)
	for i := range 5 {
		q.push(fmt.Sprint(i))
	}
	lines, dropped := q.take()
	if strings.Join(lines, ",") != "0,1,2" || dropped != 2 {
		t.Fatalf("take = %v dropped %d, want [0 1 2] dropped 2", lines, dropped)
	}
	q.push("next")
	if lines, dropped = q.take(); len(lines) != 1 || dropped != 0 {
		t.Fatalf("after take = %v dropped %d", lines, dropped)
	}
}

func TestWriteMonitorLinesReportsDrops(t *testing.T) {
	var b strings.Builder
	if err := writeMonitorLines(&b, []string{"a", "b"}, 7); err != nil {
		t.Fatal(err)
	}
	out := b.String()
	if !strings.HasPrefix(out, "a\nb\n") || !strings.HasSuffix(out, " [shellcn] 7 lines dropped: the viewer could not keep up\n") {
		t.Fatalf("output = %q", out)
	}
}

// slowClient accepts writes slowly, like a browser that can't keep up.
type slowClient struct {
	ctx   context.Context
	mu    sync.Mutex
	out   strings.Builder
	delay time.Duration
}

func (c *slowClient) Read([]byte) (int, error) { <-c.ctx.Done(); return 0, io.EOF }
func (c *slowClient) Close() error             { return nil }
func (c *slowClient) Context() context.Context { return c.ctx }
func (c *slowClient) Write(p []byte) (int, error) {
	time.Sleep(c.delay)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.Write(p)
}

func (c *slowClient) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.out.String()
}

// fakeMonitorServer answers the handshake and then floods MONITOR lines.
func fakeMonitorServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeRedis(conn)
		}
	}()
	return ln.Addr().String()
}

func serveFakeRedis(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	for {
		args, err := readRESPCommand(r)
		if err != nil {
			return
		}
		switch strings.ToUpper(args[0]) {
		case "HELLO":
			_, err = io.WriteString(conn, "-ERR unknown command 'HELLO'\r\n")
		case "MONITOR":
			if _, err = io.WriteString(conn, "+OK\r\n"); err != nil {
				return
			}
			for i := 0; ; i++ {
				if _, err := fmt.Fprintf(conn, "+1700000000.000000 [0 127.0.0.1:1] \"SET\" \"k%d\" \"v\"\r\n", i); err != nil {
					return
				}
			}
		default:
			_, err = io.WriteString(conn, "+OK\r\n")
		}
		if err != nil {
			return
		}
	}
}

func TestMonitorStreamDropsForSlowViewerAndStopsCleanly(t *testing.T) {
	addr := fakeMonitorServer(t)
	base := redisclient.NewClient(&redisclient.Options{Addr: addr, Protocol: 2, DisableIdentity: true})
	defer func() { _ = base.Close() }()
	s := &Session{client: base}

	limit := monitorQueueLimit
	monitorQueueLimit = 100
	t.Cleanup(func() { monitorQueueLimit = limit })
	time.Sleep(50 * time.Millisecond)
	baseline := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	client := &slowClient{ctx: ctx, delay: 20 * time.Millisecond}
	rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, nil, nil, nil)
	done := make(chan error, 1)
	go func() { done <- monitorStream(rc, client) }()

	dropped := regexp.MustCompile(`\[shellcn\] \d+ lines dropped`)
	deadline := time.Now().Add(5 * time.Second)
	for !dropped.MatchString(client.String()) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !dropped.MatchString(client.String()) {
		t.Fatalf("no drop notice for a slow viewer; output starts %q", truncate(client.String(), 200))
	}
	line := regexp.MustCompile(`^\d{4}-\d\d-\d\dT[0-9:.]+Z \S`)
	for _, l := range strings.Split(strings.TrimSuffix(client.String(), "\n"), "\n")[:3] {
		if !line.MatchString(l) {
			t.Fatalf("line %q is not '<RFC3339 ts> <text>'", l)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("monitorStream = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("monitorStream still running after the client left")
	}
	deadline = time.Now().Add(3 * time.Second)
	for runtime.NumGoroutine() > baseline+1 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > baseline+1 {
		t.Fatalf("goroutines %d after monitor ended, baseline %d", n, baseline)
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
