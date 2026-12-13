package plugintest

import (
	"context"
	"errors"
	"testing"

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
