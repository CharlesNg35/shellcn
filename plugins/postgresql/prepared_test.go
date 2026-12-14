package postgresql

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestResolvingAPreparedTransactionNeedsItsGidTyped(t *testing.T) {
	for _, rt := range preparedRoutes()[1:] {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, nil, map[string]string{"gid": "batch-7"}, nil, nil)
		need, err := rt.RequestConfirmation(rc, "prod")
		if err != nil {
			t.Fatal(err)
		}
		if !need.Required || need.Expected != "batch-7" {
			t.Fatalf("%s confirmation = %+v, want the gid", rt.ID, need)
		}
	}
}

func TestAMalformedGidIsInvalidInput(t *testing.T) {
	s := &Session{}
	for _, gid := range []string{"", "  ", "a\x00b", "bad\xffutf8", string(make([]byte, maxGIDBytes+1))} {
		rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, s, map[string]string{"gid": gid}, nil, nil)
		if _, err := commitPrepared(rc); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("gid %q: %v", gid, err)
		}
	}
}
