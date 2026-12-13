package redis

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"

	redisclient "github.com/redis/go-redis/v9"
)

func argsOf(line string) []string { return strings.Fields(line) }

func TestRedactsServerSecretsInConfigGet(t *testing.T) {
	table := realTable(t, redis7Fixture)
	flat := redactReply(table, argsOf("CONFIG GET *"), []any{"requirepass", "hunter2", "maxmemory", "0", "masterauth", "", "tls-key-file-pass", "x"}).([]any)
	if flat[1] != redactedValue || flat[3] != "0" || flat[5] != "" || flat[7] != redactedValue {
		t.Fatalf("flat = %v", flat)
	}
	m := redactReply(table, argsOf("config get *"), map[any]any{"masterauth": "s3cret", "maxmemory": "0"}).(map[any]any)
	if m["masterauth"] != redactedValue || m["maxmemory"] != "0" {
		t.Fatalf("map = %v", m)
	}
}

func TestRedactsACLPasswordHashes(t *testing.T) {
	table := realTable(t, redis7Fixture)
	user := redactReply(table, argsOf("ACL GETUSER default"), []any{"flags", []any{"on"}, "passwords", []any{"5e88489", "a1b2"}}).([]any)
	if fmt.Sprint(user[3]) != "[(redacted) (redacted)]" || fmt.Sprint(user[1]) != "[on]" {
		t.Fatalf("getuser = %v", user)
	}
	list := redactReply(table, argsOf("ACL LIST"), []any{"user default on #5e884898da sanitize-payload ~* &* +@all", "user ops on >clear ~app:*"}).([]any)
	want := "[user default on #(redacted) sanitize-payload ~* &* +@all user ops on >(redacted) ~app:*]"
	if fmt.Sprint(list) != want {
		t.Fatalf("list = %v", list)
	}
}

func TestRedactsSecretsInsideExec(t *testing.T) {
	table := realTable(t, redis7Fixture)
	q := &multiQueue{}
	q.after(table, argsOf("MULTI"), "OK")
	q.after(table, argsOf("GET k"), "QUEUED")
	q.after(table, argsOf("CONFIG GET masterauth"), "QUEUED")
	q.after(table, argsOf("ACL GETUSER default"), "QUEUED")
	out := q.after(table, argsOf("EXEC"), []any{"v", []any{"masterauth", "s3cret"}, []any{"passwords", []any{"h"}}}).([]any)
	if out[0] != "v" || fmt.Sprint(out[1]) != "[masterauth (redacted)]" || fmt.Sprint(out[2]) != "[passwords [(redacted)]]" {
		t.Fatalf("exec = %v", out)
	}
	if q.open || q.queued != nil {
		t.Fatal("EXEC ends the block")
	}
	// An EXEC whose block the console did not see is redacted blind.
	blind := q.after(table, argsOf("EXEC"), []any{[]any{"requirepass", "x"}}).([]any)
	if fmt.Sprint(blind) != "[[requirepass (redacted)]]" {
		t.Fatalf("untracked exec = %v", blind)
	}
}

func TestRedactsRepliesOfCommandsItCannotIdentify(t *testing.T) {
	for name, table := range map[string]*commandTable{"no table": nil, "unresolved": realTable(t, redis7Fixture)} {
		t.Run(name, func(t *testing.T) {
			got := redactReply(table, argsOf("XCONFIG GET *"), []any{"masterauth", "s3cret", "maxmemory", "0"})
			if fmt.Sprint(got) != "[masterauth (redacted) maxmemory 0]" {
				t.Fatalf("renamed CONFIG = %v", got)
			}
			nested := redactReply(table, argsOf("XEXEC"), []any{"OK", []any{"requirepass", "p"}, "user default on #abc ~*"})
			if fmt.Sprint(nested) != "[OK [requirepass (redacted)] user default on #(redacted) ~*]" {
				t.Fatalf("renamed EXEC = %v", nested)
			}
		})
	}
	if got := redactReply(nil, argsOf("HGETALL h"), []any{"password", "kept"}); fmt.Sprint(got) != "[password kept]" {
		t.Fatalf("a known read's data is not redacted: %v", got)
	}
}

// refusingServer answers every command with an error, as a server whose
// COMMAND is renamed away or denied by ACL does for COMMAND.
func refusingServer(t *testing.T, reply string) string {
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
			go func() {
				defer func() { _ = conn.Close() }()
				r := bufio.NewReader(conn)
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if strings.HasPrefix(line, "*") {
						_, _ = conn.Write([]byte("-" + reply + "\r\n"))
					}
				}
			}()
		}
	}()
	return ln.Addr().String()
}

func TestARenamedDangerousCommandNeedsTheTypedConfirmWhenCOMMANDIsRefused(t *testing.T) {
	client := redisclient.NewClient(&redisclient.Options{Addr: refusingServer(t, "ERR unknown command"), Protocol: 2, DisableIdentity: true})
	defer func() { _ = client.Close() }()
	s := &Session{}
	table := s.commands.get(context.Background(), client)
	if table != nil {
		t.Fatal("a server refusing COMMAND has no command table")
	}
	_, err := runCommand(context.Background(), s, client, table, nil, "XFLUSHDB", false)
	var held confirmationError
	if !errors.As(err, &held) || held.phrase != "XFLUSHDB" {
		t.Fatalf("err = %v: an unknown command must get the typed confirm", err)
	}
}

func TestErrorAndStatusRepliesCannotDriveTheTerminal(t *testing.T) {
	evil := "x\x1b]0;owned\x07\x1b[2J"
	client := redisclient.NewClient(&redisclient.Options{Addr: refusingServer(t, "ERR "+evil), Protocol: 2, DisableIdentity: true})
	defer func() { _ = client.Close() }()
	text, ok := renderReplyError(client.Do(context.Background(), "PING").Err())
	if !ok {
		t.Fatalf("not a reply error: %q", text)
	}
	if strings.Contains(text[len(ansiRed):len(text)-len(ansiReset)], "\x1b") || !strings.Contains(text, `\x1b]0;owned\x07`) {
		t.Fatalf("error reply = %q", text)
	}
	for _, reply := range []string{formatReply(errors.New(evil), false), formatReply(evil, true)} {
		if strings.Count(reply, "\x1b") > 2 || strings.Contains(reply, "\x07") {
			t.Fatalf("reply = %q", reply)
		}
	}
}
