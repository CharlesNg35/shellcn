package postgresql

import (
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// connectError marks a rejected login as unauthorized and anything else as
// unavailable, keeping the driver error in the chain for the core's
// transport classification.
func connectError(what string, err error) error {
	sentinel := plugin.ErrUnavailable
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && (pgErr.Code == "28P01" || pgErr.Code == "28000") {
		sentinel = plugin.ErrUnauthorized
	}
	return fmt.Errorf("%w: %s: %w", sentinel, what, err)
}
