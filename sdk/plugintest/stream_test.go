package plugintest

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestStreamClientErrIsTheHandlerResult(t *testing.T) {
	gone := errors.New("client gone")
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, nil, nil, nil, nil)
	c := OpenStream(t, rc, func(_ *plugin.RequestContext, s plugin.ClientStream) error {
		<-s.Context().Done()
		return gone
	})
	if c.Err() != nil {
		t.Fatalf("Err before Close = %v", c.Err())
	}
	c.Close()
	if !errors.Is(c.Err(), gone) {
		t.Fatalf("Err = %v, want the handler's error", c.Err())
	}
}

func TestStreamClientGreetingDoesNotBlockSend(t *testing.T) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	c := OpenStream(t, rc, func(_ *plugin.RequestContext, s plugin.ClientStream) error {
		enc := json.NewEncoder(s)
		if err := enc.Encode(map[string]any{"info": true}); err != nil {
			return err
		}
		var req map[string]any
		if err := json.NewDecoder(s).Decode(&req); err != nil {
			return err
		}
		return enc.Encode(map[string]any{"echo": req["q"]})
	})
	if got := c.Request(map[string]any{"q": "hi"}); got["echo"] != "hi" {
		t.Fatalf("reply = %v", got)
	}
}

func TestStreamClientCloseIgnoresUnreadFrames(t *testing.T) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	c := OpenStream(t, rc, func(_ *plugin.RequestContext, s plugin.ClientStream) error {
		enc := json.NewEncoder(s)
		for i := range 5000 {
			if err := enc.Encode(map[string]any{"n": i}); err != nil {
				return nil
			}
		}
		return nil
	})
	closed := make(chan struct{})
	go func() {
		c.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("Close hung on frames the test never read")
	}
}
