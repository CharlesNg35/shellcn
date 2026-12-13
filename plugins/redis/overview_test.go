package redis

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	redisclient "github.com/redis/go-redis/v9"
)

// infoSections mirrors where a real Redis server reports each INFO field.
var infoSections = map[string]string{
	"server":      "redis_version:7.4.1\r\nredis_mode:standalone\r\n",
	"replication": "role:master\r\nconnected_slaves:0\r\n",
	"clients":     "connected_clients:3\r\nblocked_clients:0\r\n",
	"memory":      "used_memory:1048576\r\nused_memory_human:1.00M\r\n",
	"stats":       "instantaneous_ops_per_sec:4\r\nkeyspace_hits:7\r\nkeyspace_misses:0\r\n",
	"keyspace":    "db0:keys=2,expires=0,avg_ttl=0\r\n",
}

// fakeInfoServer answers INFO with exactly the requested sections, the way
// Redis does, and rejects everything else.
func fakeInfoServer(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveInfo(conn)
		}
	}()
	return ln.Addr().String()
}

func serveInfo(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	for {
		args, err := readCommand(r)
		if err != nil {
			return
		}
		if len(args) == 0 || !strings.EqualFold(args[0], "INFO") {
			_, _ = fmt.Fprintf(conn, "-ERR unknown command\r\n")
			continue
		}
		var b strings.Builder
		for _, section := range args[1:] {
			if body, ok := infoSections[strings.ToLower(section)]; ok {
				fmt.Fprintf(&b, "# %s\r\n%s\r\n", section, body)
			}
		}
		_, _ = fmt.Fprintf(conn, "$%d\r\n%s\r\n", b.Len(), b.String())
	}
}

func readCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "*")))
	if err != nil {
		return nil, err
	}
	args := make([]string, 0, n)
	for range n {
		head, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		size, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(head, "$")))
		if err != nil {
			return nil, err
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func TestOverviewReportsTheServerRole(t *testing.T) {
	client := redisclient.NewClient(&redisclient.Options{Addr: fakeInfoServer(t), Protocol: 2, DisableIdentity: true})
	t.Cleanup(func() { _ = client.Close() })
	s := &Session{client: client, opts: options{Timeout: 5 * time.Second}}

	out, err := callRoute(s, overview, nil, nil)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	got := out.(map[string]any)
	if got["role"] != "master" {
		t.Fatalf("overview role = %v, want master from INFO replication", got["role"])
	}
	if got["redis_version"] != "7.4.1" || got["used_memory"] != float64(1048576) {
		t.Fatalf("overview lost other sections: %#v", got)
	}
}

func TestOverviewReportsKeysMemoryAndHitRatio(t *testing.T) {
	client := redisclient.NewClient(&redisclient.Options{Addr: fakeInfoServer(t), Protocol: 2, DisableIdentity: true})
	t.Cleanup(func() { _ = client.Close() })
	s := &Session{client: client, opts: options{Timeout: 5 * time.Second}}

	out, err := callRoute(s, overview, nil, nil)
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	got := out.(map[string]any)
	if got["keys"] != int64(2) || got["expires"] != int64(0) {
		t.Fatalf("key counts = %v/%v, want 2/0 from the db0 keyspace line", got["keys"], got["expires"])
	}
	if got["used_memory"] != float64(1048576) || got["connected_clients"] != float64(3) {
		t.Fatalf("typed fields must be numbers: %#v", got)
	}
	if got["hit_ratio"] != float64(100) {
		t.Fatalf("hit ratio = %v, want 100 (7 hits, no misses)", got["hit_ratio"])
	}
}

func TestHitRatioRoundsToOneDecimal(t *testing.T) {
	if r, ok := hitRatio("2", "1"); !ok || r != 66.7 {
		t.Fatalf("hitRatio(2,1) = %v %v, want 66.7", r, ok)
	}
	if _, ok := hitRatio("0", "0"); ok {
		t.Fatal("no lookups has no ratio")
	}
}
