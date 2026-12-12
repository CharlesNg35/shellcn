package postgresql

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// sqlstateInsufficientPrivilege is raised when the role lacks a privilege,
// including signalling a backend it does not own.
const sqlstateInsufficientPrivilege = "42501"

// deniedByServer reports errors that mean the server refused the role, which
// the API reports as forbidden with the server's reason.
func deniedByServer(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == sqlstateInsufficientPrivilege
}
