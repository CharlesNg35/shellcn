package server_test

import (
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

var secretSaves atomic.Int32

func TestRedactedAndRevealedResponsesAreNotCached(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/connections/c-op/x/tester.secret", "/api/connections/c-op/x/tester.secret.reveal"} {
		resp := h.do(t, http.MethodGet, path, "op", nil)
		if resp.Status != http.StatusOK {
			t.Fatalf("%s: status %d (%s)", path, resp.Status, resp.Body)
		}
		if got := resp.Header.Get("Cache-Control"); got != "no-store" {
			t.Fatalf("%s: Cache-Control = %q, want no-store", path, got)
		}
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.list", "op", nil); resp.Header.Get("Cache-Control") == "no-store" {
		t.Fatal("ordinary responses should keep default caching headers")
	}
}

func TestWriteRefusesAMaskedValueEchoedBack(t *testing.T) {
	h := newHarness(t)
	secretSaves.Store(0)
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/x/tester.secret.save", "op", strings.NewReader(`{"token":"********"}`))
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("masked save: want 400, got %d (%s)", resp.Status, resp.Body)
	}
	if secretSaves.Load() != 0 {
		t.Fatal("handler ran with a masked value")
	}
	if resp := h.do(t, http.MethodPost, "/api/connections/c-op/x/tester.secret.save", "op", strings.NewReader(`{"token":"new"}`)); resp.Status != http.StatusOK {
		t.Fatalf("real save: want 200, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestShowOnceResponseIsNotCached(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections/c-op/x/tester.key.create", "op", strings.NewReader(`{}`))
	if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), "tok_live_1") {
		t.Fatalf("status %d body %s", resp.Status, resp.Body)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
}

func TestCredentialsInsideAValueAreMasked(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.dsn", "op", nil)
	body := string(resp.Body)
	if resp.Status != http.StatusOK || strings.Contains(body, "s3cr3t") || !strings.Contains(body, "postgres://app:********@db/prod") {
		t.Fatalf("status %d body %s", resp.Status, body)
	}
}
