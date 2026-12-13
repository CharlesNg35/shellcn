package redis

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestSubscribeStreamsPublishedMessagesUntilClosed(t *testing.T) {
	s, m := memorySession(t, 100)
	ctx, cancel := context.WithCancel(context.Background())
	client := &slowClient{ctx: ctx}
	done := make(chan error, 1)
	go func() {
		rc := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, s, map[string]string{"channel": "orders:*"}, nil, nil)
		done <- subscribeStream(rc, client)
	}()

	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(client.String(), "Subscribed to") {
		if time.Now().After(deadline) {
			t.Fatalf("no subscription banner: %q", client.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Publish("orders:eu", "order 42\nshipped")
	m.Publish("other", "ignored")
	for !strings.Contains(client.String(), "orders:eu order 42 shipped") {
		if time.Now().After(deadline) {
			t.Fatalf("message not streamed: %q", client.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("stream ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream did not end after the viewer left")
	}
	if strings.Contains(client.String(), "ignored") {
		t.Fatal("a message outside the pattern was shown")
	}
}

func TestPubsubLineIsBounded(t *testing.T) {
	line := pubsubLine(&redisclient.Message{Channel: "c", Payload: strings.Repeat("é", pubsubPayloadLimit)})
	if len(line) > pubsubPayloadLimit+64 || !strings.Contains(line, "bytes)") {
		t.Fatalf("long payload not cut: %d bytes", len(line))
	}
}

// A feed that panics ends the stream with an error, never a silent stall.
func TestSubscribeEndsWhenItsFeedPanics(t *testing.T) {
	formatPubsub = func(*redisclient.Message) string { panic("formatter broke") }
	t.Cleanup(func() { formatPubsub = pubsubLine })
	s, m := memorySession(t, 100)
	client := &slowClient{ctx: context.Background()}
	done := make(chan error, 1)
	go func() {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, map[string]string{"channel": "orders"}, nil, nil)
		done <- subscribeStream(rc, client)
	}()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(client.String(), "Subscribed to") {
		if time.Now().After(deadline) {
			t.Fatalf("no subscription banner: %q", client.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.Publish("orders", "order 42")
	select {
	case err := <-done:
		if !errors.Is(err, plugin.ErrPanicked) {
			t.Fatalf("stream ended with %v, want ErrPanicked", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the stream stayed open after its feed panicked")
	}
}
