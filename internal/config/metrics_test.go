package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/charlesng35/shellcn/internal/config"
)

func TestMetricsListenerBindsLoopbackByDefault(t *testing.T) {
	cfg, err := config.Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.MetricsAddr != config.MetricsAddrAuto {
		t.Fatalf("default metrics_addr = %q", cfg.Server.MetricsAddr)
	}
	for _, serverAddr := range []string{":8081", "0.0.0.0:8081", "[::]:8081"} {
		got, err := config.ServerConfig{Addr: serverAddr, MetricsAddr: config.MetricsAddrAuto}.MetricsListenAddr()
		if err != nil || got != "127.0.0.1:8083" {
			t.Errorf("server.addr %q: metrics listener %q, %v; want 127.0.0.1:8083", serverAddr, got, err)
		}
	}
	if got, _ := (config.ServerConfig{Addr: ":8081", MetricsAddr: ""}).MetricsListenAddr(); got != "" {
		t.Errorf("empty metrics_addr must turn the listener off, got %q", got)
	}
	if got, _ := (config.ServerConfig{Addr: ":8081", MetricsAddr: "10.0.0.5:9100"}).MetricsListenAddr(); got != "10.0.0.5:9100" {
		t.Errorf("explicit metrics_addr = %q", got)
	}
}

func TestMetricsTokenFromEnvOrFile(t *testing.T) {
	t.Setenv("SHELLCN_SERVER_METRICS_TOKEN", "from-env")
	cfg, err := config.Load(t.TempDir())
	if err != nil || cfg.Server.MetricsToken != "from-env" {
		t.Fatalf("env token = %q, %v", cfg.Server.MetricsToken, err)
	}

	t.Setenv("SHELLCN_SERVER_METRICS_TOKEN", "")
	file := filepath.Join(t.TempDir(), "metrics-token")
	if err := os.WriteFile(file, []byte("from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELLCN_SERVER_METRICS_TOKEN_FILE", file)
	cfg, err = config.Load(t.TempDir())
	if err != nil || cfg.Server.MetricsToken != "from-file" {
		t.Fatalf("file token = %q, %v", cfg.Server.MetricsToken, err)
	}

	if err := os.WriteFile(file, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.Load(t.TempDir()); err == nil {
		t.Fatal("an empty token file must fail loudly rather than turn the token off")
	}
}
