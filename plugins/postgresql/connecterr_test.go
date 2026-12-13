package postgresql

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestConnectErrorSeparatesRejectedLoginsFromTransport(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"bad password", &pgconn.PgError{Code: "28P01", Message: "password authentication failed"}, plugin.ErrUnauthorized},
		{"unknown role", &pgconn.PgError{Code: "28000", Message: `role "x" does not exist`}, plugin.ErrUnauthorized},
		{"missing database", &pgconn.PgError{Code: "3D000"}, plugin.ErrUnavailable},
		{"refused", refused, plugin.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := connectError("PostgreSQL ping", tc.err)
			if !errors.Is(got, tc.want) || !errors.Is(got, tc.err) {
				t.Fatalf("connectError(%v) = %v, want %v wrapping the driver error", tc.err, got, tc.want)
			}
		})
	}
}
