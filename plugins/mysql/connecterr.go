package mysql

import (
	"errors"
	"fmt"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ER_ACCESS_DENIED_ERROR and ER_ACCESS_DENIED_NO_PASSWORD_ERROR.
const (
	errAccessDenied         = 1045
	errAccessDeniedNoPasswd = 1698
)

// connectError marks a rejected login as unauthorized and anything else as
// unavailable, keeping the driver error in the chain for the core's
// transport classification.
func connectError(what string, err error) error {
	sentinel := plugin.ErrUnavailable
	var myErr *mysqldriver.MySQLError
	if errors.As(err, &myErr) && (myErr.Number == errAccessDenied || myErr.Number == errAccessDeniedNoPasswd) {
		sentinel = plugin.ErrUnauthorized
	}
	return fmt.Errorf("%w: %s: %w", sentinel, what, err)
}
