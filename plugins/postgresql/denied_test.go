package postgresql

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestServerRefusalsMapToForbiddenWithTheReason(t *testing.T) {
	err := pgErr(&pgconn.PgError{Code: "42501", Message: "permission denied to terminate process"})
	if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(err.Error(), "permission denied to terminate process") {
		t.Fatalf("42501 = %v, want forbidden carrying the server's reason", err)
	}
	if err := pgErr(&pgconn.PgError{Code: "57P01", Message: "admin shutdown"}); !errors.Is(err, plugin.ErrUnavailable) {
		t.Fatalf("other server errors should stay unavailable, got %v", err)
	}
}
