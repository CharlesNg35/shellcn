package config_test

import (
	"os"
	"path/filepath"
	"strings"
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

func TestMetricsListenerPlan(t *testing.T) {
	base := func(metricsAddr, token, proxyAddr string) config.Config {
		return config.Config{
			Server: config.ServerConfig{Addr: ":8081", MetricsAddr: metricsAddr, MetricsToken: token},
			Proxy:  config.ProxyConfig{Addr: proxyAddr},
		}
	}
	plan, err := base(config.MetricsAddrAuto, "", "").MetricsListener()
	if err != nil || plan.Addr != "127.0.0.1:8083" || !plan.Auto || plan.RequireToken || len(plan.Warnings) != 0 {
		t.Fatalf("default plan = %+v, %v", plan, err)
	}

	plan, _ = base(config.MetricsAddrAuto, "", ":8083").MetricsListener()
	if plan.Addr != "" || len(plan.Warnings) != 1 {
		t.Fatalf("auto on the proxy's port must be skipped with a warning: %+v", plan)
	}

	plan, _ = base("0.0.0.0:9100", "scrape-secret", "").MetricsListener()
	if !plan.RequireToken || plan.Auto {
		t.Fatalf("an exposed listener with a token configured must ask for it: %+v", plan)
	}
	plan, _ = base("0.0.0.0:9100", "", "").MetricsListener()
	if plan.RequireToken || len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "metrics exposed without auth") {
		t.Fatalf("an exposed listener without a token must warn: %+v", plan)
	}
	for _, loopback := range []string{"127.0.0.1:9100", "[::1]:9100", "localhost:9100"} {
		plan, _ = base(loopback, "scrape-secret", "").MetricsListener()
		if plan.RequireToken || len(plan.Warnings) != 0 {
			t.Errorf("%s is loopback: %+v", loopback, plan)
		}
	}
}

func TestMetricsTokenFileReadableByOthersWarns(t *testing.T) {
	file := filepath.Join(t.TempDir(), "metrics-token")
	if err := os.WriteFile(file, []byte("tok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Server: config.ServerConfig{Addr: ":8081", MetricsAddr: config.MetricsAddrAuto, MetricsTokenFile: file}}
	plan, _ := cfg.MetricsListener()
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "readable by other users") {
		t.Fatalf("a 0644 token file must warn: %+v", plan)
	}
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if plan, _ := cfg.MetricsListener(); len(plan.Warnings) != 0 {
		t.Fatalf("a 0600 token file must not warn: %+v", plan)
	}
}
