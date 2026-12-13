package redis

import (
	"fmt"

	redisclient "github.com/redis/go-redis/v9"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// connectError marks a rejected login as unauthorized and anything else as
// unavailable, keeping the client error in the chain for the core's
// transport classification.
func connectError(what string, err error) error {
	sentinel := plugin.ErrUnavailable
	if redisclient.HasErrorPrefix(err, "WRONGPASS") || redisclient.HasErrorPrefix(err, "NOAUTH") {
		sentinel = plugin.ErrUnauthorized
	}
	return fmt.Errorf("%w: %s: %w", sentinel, what, err)
}
