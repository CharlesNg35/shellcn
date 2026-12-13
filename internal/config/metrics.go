package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

// MetricsAddrAuto derives the metrics listener from server.addr.
const MetricsAddrAuto = "auto"

// MetricsListenAddr resolves the dedicated /metrics listener; "" means off.
// The derived address is always loopback, so only this host can scrape it.
func (c ServerConfig) MetricsListenAddr() (string, error) {
	addr := strings.TrimSpace(c.MetricsAddr)
	if addr != MetricsAddrAuto {
		return addr, nil
	}
	_, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return "", fmt.Errorf("config: derive server.metrics_addr from server.addr %q: %w", c.Addr, err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n >= 65534 {
		return "", fmt.Errorf("config: derive server.metrics_addr from server.addr %q: set server.metrics_addr", c.Addr)
	}
	return net.JoinHostPort("127.0.0.1", strconv.Itoa(n+2)), nil
}

func (c *ServerConfig) resolveMetricsToken() error {
	if c.MetricsToken != "" || c.MetricsTokenFile == "" {
		return nil
	}
	raw, err := os.ReadFile(c.MetricsTokenFile)
	if err != nil {
		return fmt.Errorf("config: read server.metrics_token_file: %w", err)
	}
	c.MetricsToken = strings.TrimSpace(string(raw))
	if c.MetricsToken == "" {
		return fmt.Errorf("config: server.metrics_token_file %q is empty", c.MetricsTokenFile)
	}
	return nil
}
