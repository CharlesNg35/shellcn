package eino

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/ai/engine"
)

func firstError(ctx context.Context, t *testing.T, p *Provider) engine.StreamEvent {
	t.Helper()
	ch, err := p.Stream(ctx, engine.ChatRequest{Model: "m", Messages: []engine.Message{{Role: engine.RoleUser, Content: "hi"}}, MaxSteps: 1}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	for ev := range ch {
		if ev.Type == engine.EventError {
			return ev
		}
	}
	t.Fatal("no error event")
	return engine.StreamEvent{}
}

func failingProvider(t *testing.T, status int, body string) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	p, err := NewOpenAI(context.Background(), Config{APIKey: "k", BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestProviderHTTPErrorsBecomeActionableMessages(t *testing.T) {
	cases := []struct {
		name   string
		status int
		want   string
	}{
		{"unauthorized", http.StatusUnauthorized, "The provider rejected the API key. Check the key in the provider settings."},
		{"forbidden", http.StatusForbidden, "The provider rejected the API key. Check the key in the provider settings."},
		{"not found", http.StatusNotFound, "Model not found. Check the model name in the provider settings."},
		{"rate limited", http.StatusTooManyRequests, "Rate limited by the provider. Try again shortly."},
		{"server error", http.StatusInternalServerError, "The provider is unavailable (upstream model overloaded). Try again later."},
		{"bad gateway", http.StatusBadGateway, "The provider is unavailable (upstream model overloaded). Try again later."},
		{"bad request", http.StatusBadRequest, "The provider rejected the request (upstream model overloaded)."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := failingProvider(t, tc.status, `{"error":{"message":"upstream model overloaded","type":"x"}}`)
			ev := firstError(context.Background(), t, p)
			if ev.Err != tc.want {
				t.Fatalf("Err = %q, want %q", ev.Err, tc.want)
			}
			if !strings.Contains(ev.Detail, "status code") {
				t.Fatalf("Detail = %q, want the raw provider error kept for the log", ev.Detail)
			}
		})
	}
}

func TestProviderUnreachableIsExplained(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	p, err := NewOpenAI(context.Background(), Config{APIKey: "k", BaseURL: "http://" + addr, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if got := firstError(context.Background(), t, p).Err; got != "Could not reach the provider. Check its base URL and the network." {
		t.Fatalf("Err = %q", got)
	}
}

func TestProviderTimeoutIsExplained(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	p, err := NewOpenAI(context.Background(), Config{APIKey: "k", BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if got := firstError(ctx, t, p).Err; got != "The provider did not respond in time. Try again." {
		t.Fatalf("Err = %q", got)
	}
}

func TestAnthropicErrorsAreMapped(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
	}))
	t.Cleanup(srv.Close)
	p, err := NewAnthropic(context.Background(), Config{APIKey: "k", BaseURL: srv.URL, Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if got := firstError(context.Background(), t, p).Err; got != "The provider rejected the API key. Check the key in the provider settings." {
		t.Fatalf("Err = %q", got)
	}
}

func TestDescribeStatusKeepsUpstreamMessageShort(t *testing.T) {
	got := describeStatus(503, clip(strings.Repeat("overloaded ", 100)))
	if len([]rune(got)) > upstreamMessageLimit+60 {
		t.Fatalf("message not clipped: %d runes", len([]rune(got)))
	}
}
