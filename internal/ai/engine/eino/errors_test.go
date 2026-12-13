package eino

import (
	"context"
	"errors"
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
	return failingProviderOf(t, status, "application/json", body)
}

func failingProviderOf(t *testing.T, status int, contentType, body string) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", contentType)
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

// A proxy's own error page can name internal hosts; only a provider's JSON
// error message reaches the user, and even that without URLs or addresses.
func TestNonJSONProviderBodiesNeverReachTheUser(t *testing.T) {
	cases := []struct {
		name, contentType, body, want string
		status                        int
	}{
		{"html 502", "text/html", "<html><body>Bad gateway from nginx at http://10.0.0.5/v1</body></html>", "The provider is unavailable. Try again later.", http.StatusBadGateway},
		{"plain-text 500", "text/plain", "upstream connect error to 10.0.0.5:8080 reset", "The provider is unavailable. Try again later.", http.StatusInternalServerError},
		{"json with a url", "application/json", `{"error":{"message":"model busy, see https://internal.example/status or 10.0.0.5:443"}}`, "The provider is unavailable. Try again later.", http.StatusServiceUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := firstError(context.Background(), t, failingProviderOf(t, tc.status, tc.contentType, tc.body))
			if ev.Err != tc.want {
				t.Fatalf("Err = %q, want %q", ev.Err, tc.want)
			}
			for _, leak := range []string{"10.0.0.5", "http", "<html", "nginx", "internal.example"} {
				if strings.Contains(ev.Err, leak) {
					t.Fatalf("Err %q leaks %q", ev.Err, leak)
				}
			}
		})
	}
}

func TestAnUnclassifiedFailureIsAFixedSentence(t *testing.T) {
	got := describeProviderError(errors.New("dial http://10.0.0.5/v1: something odd"))
	if got != "The provider failed to answer. Try again, or check the provider settings." {
		t.Fatalf("got %q", got)
	}
}

// A provider stream that ends before any chunk used to dereference a nil
// message and take the whole server down.
func TestAnEmptyProviderStreamIsAnErrorNotACrash(t *testing.T) {
	ev := firstError(context.Background(), t, failingProviderOf(t, http.StatusOK, "text/event-stream", "data: [DONE]\n\n"))
	if ev.Err != "The provider returned an empty answer. Try again." {
		t.Fatalf("error = %q", ev.Err)
	}
}

// A tool call on a request that offered no tools ends the turn with the text
// so far instead of calling a nil executor.
func TestAToolCallWithoutAnExecutorEndsTheTurn(t *testing.T) {
	call := `{"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"Title","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"x","arguments":"{}"}}]},"finish_reason":null}]}`
	p := failingProviderOf(t, http.StatusOK, "text/event-stream", "data: "+call+"\n\ndata: [DONE]\n\n")
	ch, err := p.Stream(context.Background(), engine.ChatRequest{Model: "m", Messages: []engine.Message{{Role: engine.RoleUser, Content: "hi"}}, MaxSteps: 1}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	var text strings.Builder
	done := false
	for ev := range ch {
		switch ev.Type {
		case engine.EventTextDelta:
			text.WriteString(ev.Text)
		case engine.EventDone:
			done = true
		case engine.EventError:
			t.Fatalf("error event: %s", ev.Err)
		}
	}
	if !done || text.String() != "Title" {
		t.Fatalf("done=%v text=%q", done, text.String())
	}
}

// A null delta followed by stop is an empty answer, not a silent end.
func TestANullDeltaAnswerIsAnEmptyResponse(t *testing.T) {
	chunk := `{"id":"c","object":"chat.completion.chunk","created":0,"model":"m","choices":[{"index":0,"delta":null,"finish_reason":"stop"}]}`
	p := failingProviderOf(t, http.StatusOK, "text/event-stream", "data: "+chunk+"\n\ndata: [DONE]\n\n")
	ch, err := p.Stream(context.Background(), engine.ChatRequest{Model: "m", Messages: []engine.Message{{Role: engine.RoleUser, Content: "hi"}}, MaxSteps: 1}, nil)
	if err != nil {
		t.Fatalf("stream: %v", err)
	}
	var last engine.StreamEvent
	for ev := range ch {
		last = ev
	}
	if last.Type != engine.EventError || last.Err != describeProviderError(errEmptyResponse) {
		t.Fatalf("last event = %+v, want the empty-answer error", last)
	}
}
