package mongodb

import (
	"errors"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/auth"
	"go.mongodb.org/mongo-driver/v2/x/mongo/driver/topology"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// connectError marks a rejected login as unauthorized and anything else as
// unavailable. A failed handshake usually surfaces as a server selection
// timeout, with the authentication error only on the server's last error.
func connectError(what string, err error) error {
	sentinel := plugin.ErrUnavailable
	if isAuthFailure(err) {
		sentinel = plugin.ErrUnauthorized
	}
	return fmt.Errorf("%w: %s: %w", sentinel, what, err)
}

func isAuthFailure(err error) bool {
	var authErr *auth.Error
	if errors.As(err, &authErr) {
		return true
	}
	var selection topology.ServerSelectionError
	if !errors.As(err, &selection) {
		return false
	}
	for _, server := range selection.Desc.Servers {
		if server.LastError != nil && errors.As(server.LastError, &authErr) {
			return true
		}
	}
	return false
}
