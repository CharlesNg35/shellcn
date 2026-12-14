package config

import (
	"fmt"
	"net"
	"net/netip"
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

// MetricsListener is how the dedicated /metrics listener is to be served.
type MetricsListener struct {
	// Addr is where to listen; "" means no listener.
	Addr string
	// Auto marks a derived address: if it cannot be bound the server skips
	// the listener with a warning instead of refusing to start.
	Auto bool
	// RequireToken makes the listener ask for the scrape token, as the main
	// listener does; set when a token exists and Addr is not loopback.
	RequireToken bool
	// Warnings are logged at startup.
	Warnings []string
}

// MetricsListener plans the dedicated listener from server.metrics_addr. A
// derived address that would land on the proxy listener's port is skipped.
func (c Config) MetricsListener() (MetricsListener, error) {
	auto := strings.TrimSpace(c.Server.MetricsAddr) == MetricsAddrAuto
	addr, err := c.Server.MetricsListenAddr()
	if err != nil || addr == "" {
		return MetricsListener{}, err
	}
	plan := MetricsListener{Addr: addr, Auto: auto}
	if auto {
		if proxy, err := c.Proxy.ListenAddr(c.Server.Addr); err == nil && samePort(proxy, addr) {
			plan.Addr = ""
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("metrics listener skipped: the derived address %s is the proxy listener's port; set server.metrics_addr", addr))
			return plan, nil
		}
	}
	if !loopbackListen(addr) {
		if c.Server.MetricsToken != "" {
			plan.RequireToken = true
		} else {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("metrics exposed without auth on %s: anyone who reaches it can scrape /metrics; set server.metrics_token or bind 127.0.0.1", addr))
		}
	}
	if w := c.Server.metricsTokenFileWarning(); w != "" {
		plan.Warnings = append(plan.Warnings, w)
	}
	return plan, nil
}

func samePort(a, b string) bool {
	_, pa, errA := net.SplitHostPort(a)
	_, pb, errB := net.SplitHostPort(b)
	return errA == nil && errB == nil && pa == pb
}

// loopbackListen reports whether a listen address only accepts this host. An
// empty host or a hostname other than localhost may listen elsewhere.
func loopbackListen(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

func (c ServerConfig) metricsTokenFileWarning() string {
	if c.MetricsTokenFile == "" {
		return ""
	}
	info, err := os.Stat(c.MetricsTokenFile)
	if err != nil || info.Mode().Perm()&0o077 == 0 {
		return ""
	}
	return fmt.Sprintf("server.metrics_token_file %s is readable by other users (mode %04o); restrict it with chmod 600", c.MetricsTokenFile, info.Mode().Perm())
}
