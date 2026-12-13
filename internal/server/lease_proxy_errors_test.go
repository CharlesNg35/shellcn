package server_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/livelease"
)

func claimRemoteLease(t *testing.T, h *harness, urls ...string) {
	t.Helper()
	leases := livelease.NewStoreLeaseRegistry(h.store.LiveStateLeases)
	lease, err := leases.Claim(context.Background(), livelease.SessionLeaseKey("c-op", "op"), livelease.NewInstanceRef("remote-instance", urls...), livelease.ClaimOptions{
		Mode: livelease.ClaimExclusive,
		TTL:  time.Minute,
	})
	if err != nil {
		t.Fatalf("claim remote session lease: %v", err)
	}
	t.Cleanup(func() { _ = lease.Release(context.Background()) })
}

// The instance holding a session is gateway infrastructure: when it cannot be
// reached the person reads why, never the peer's internal address.
func TestUnreachableLeaseHolderHidesItsAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := ln.Addr().String()
	_ = ln.Close()

	dropping := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			_, _ = w.Write([]byte("ok"))
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(dropping.Close)

	for _, tc := range []struct{ name, url string }{
		{"probe fails", "http://" + closed},
		{"proxied request fails", dropping.URL},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			claimRemoteLease(t, h, tc.url)
			resp := h.do(t, http.MethodGet, "/api/connections/c-op/session", "op", nil)
			var env struct {
				Error string `json:"error"`
			}
			_ = json.Unmarshal(resp.Body, &env)
			host := strings.TrimPrefix(tc.url, "http://")
			if resp.Status != http.StatusServiceUnavailable || strings.Contains(string(resp.Body), host) ||
				env.Error != "the gateway instance holding this session is not reachable" {
				t.Fatalf("status %d body %s", resp.Status, resp.Body)
			}
		})
	}
}
