package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	redisclient "github.com/redis/go-redis/v9"
)

// The fixtures are real COMMAND and COMMAND DOCS output (RESP2), captured
// from Redis 6 and 7 servers so classification is tested against what Redis
// says, not what we assume. Regenerate one with:
//
//	SHELLCN_REDIS_CAPTURE=host:port go test -run TestCaptureCommandFixture ./plugins/redis/
const (
	redis7Fixture = "testdata/redis7_commands.json"
	redis6Fixture = "testdata/redis6_commands.json"
)

type capturedCommands struct {
	Version string `json:"version"`
	Command []any  `json:"command"`
	Docs    []any  `json:"docs"`
}

func TestCaptureCommandFixture(t *testing.T) {
	addr := os.Getenv("SHELLCN_REDIS_CAPTURE")
	if addr == "" {
		t.Skip("set SHELLCN_REDIS_CAPTURE=host:port to refresh the fixture")
	}
	ctx := context.Background()
	client := redisclient.NewClient(&redisclient.Options{Addr: addr, Protocol: 2, DisableIdentity: true})
	defer func() { _ = client.Close() }()
	command, err := client.Do(ctx, "COMMAND").Slice()
	if err != nil {
		t.Fatal(err)
	}
	// Redis 6 has no COMMAND DOCS.
	docs, _ := client.Do(ctx, "COMMAND", "DOCS").Slice()
	info, err := client.Info(ctx, "server").Result()
	if err != nil {
		t.Fatal(err)
	}
	version := ""
	for _, line := range strings.Split(info, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "redis_version:"); ok {
			version = v
		}
	}
	out, err := json.Marshal(capturedCommands{Version: version, Command: command, Docs: docs})
	if err != nil {
		t.Fatal(err)
	}
	major, _, _ := strings.Cut(version, ".")
	path := filepath.FromSlash("testdata/redis" + major + "_commands.json")
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

// realTable builds the console's command table from captured output.
func realTable(t *testing.T, fixture string) *commandTable {
	t.Helper()
	raw, err := os.ReadFile(filepath.FromSlash(fixture))
	if err != nil {
		t.Fatal(err)
	}
	var captured capturedCommands
	if err := json.Unmarshal(raw, &captured); err != nil {
		t.Fatal(err)
	}
	table, err := buildCommandTable(captured.Command, captured.Docs)
	if err != nil {
		t.Fatal(fmt.Errorf("fixture from Redis %s: %w", captured.Version, err))
	}
	return table
}

// TestRenamedCommandKeepsItsRisk runs against a server started with
// --rename-command FLUSHDB XFLUSHDB --rename-command CONFIG XCONFIG.
func TestRenamedCommandKeepsItsRisk(t *testing.T) {
	addr := os.Getenv("SHELLCN_REDIS_RENAMED")
	if addr == "" {
		t.Skip("set SHELLCN_REDIS_RENAMED=host:port of a server with renamed commands")
	}
	ctx := context.Background()
	client := redisclient.NewClient(&redisclient.Options{Addr: addr, DisableIdentity: true})
	defer func() { _ = client.Close() }()
	table, err := loadCommandTable(ctx, client)
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]commandRisk{
		"XFLUSHDB":                riskDangerous,
		"XCONFIG SET maxmemory 1": riskDangerous,
		"XCONFIG GET maxmemory":   riskRead,
		"NOSUCHCOMMAND":           riskDangerous,
	} {
		args := strings.Fields(line)
		table.resolve(ctx, client, args[0])
		if got := classifyCommand(table, args); got != want {
			t.Errorf("%s: risk %d, want %d", line, got, want)
		}
	}
	if got := specName(table, []string{"xconfig", "set", "a", "b"}); got != "XCONFIG SET" {
		t.Errorf("typed name = %q", got)
	}
}
