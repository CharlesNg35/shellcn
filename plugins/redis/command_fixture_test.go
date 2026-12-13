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

// commandFixture is real COMMAND and COMMAND DOCS output (RESP2), captured
// from a Redis 7 server so classification is tested against what Redis says,
// not what we assume. Regenerate with:
//
//	SHELLCN_REDIS_CAPTURE=host:port go test -run TestCaptureCommandFixture ./plugins/redis/
const commandFixture = "testdata/redis7_commands.json"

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
	docs, err := client.Do(ctx, "COMMAND", "DOCS").Slice()
	if err != nil {
		t.Fatal(err)
	}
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
	if err := os.WriteFile(filepath.FromSlash(commandFixture), out, 0o644); err != nil {
		t.Fatal(err)
	}
}

// realTable builds the console's command table from the captured output.
func realTable(t *testing.T) *commandTable {
	t.Helper()
	raw, err := os.ReadFile(filepath.FromSlash(commandFixture))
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
