package mongodb

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/auth"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/description"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/topology"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestConnectErrorSeparatesRejectedLoginsFromTransport(t *testing.T) {
	selection := func(last error) error {
		return topology.ServerSelectionError{
			Wrapped: context.DeadlineExceeded,
			Desc:    description.Topology{Servers: []description.Server{{LastError: last}}},
		}
	}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"auth during the handshake", fmt.Errorf("connection(): %w", &auth.Error{}), plugin.ErrUnauthorized},
		{"auth behind a selection timeout", selection(fmt.Errorf("handshake: %w", &auth.Error{})), plugin.ErrUnauthorized},
		{"plain selection timeout", selection(errors.New("dial tcp: connection refused")), plugin.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := connectError("MongoDB ping", tc.err)
			if !errors.Is(got, tc.want) {
				t.Fatalf("connectError(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
