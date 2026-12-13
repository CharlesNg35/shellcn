package mysql

import (
	"errors"
	"net"
	"os"
	"syscall"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestConnectErrorSeparatesRejectedLoginsFromTransport(t *testing.T) {
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"access denied", &mysqldriver.MySQLError{Number: 1045, Message: "Access denied for user"}, plugin.ErrUnauthorized},
		{"no password", &mysqldriver.MySQLError{Number: 1698}, plugin.ErrUnauthorized},
		{"unknown database", &mysqldriver.MySQLError{Number: 1049}, plugin.ErrUnavailable},
		{"refused", refused, plugin.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := connectError("MySQL ping", tc.err)
			if !errors.Is(got, tc.want) || !errors.Is(got, tc.err) {
				t.Fatalf("connectError(%v) = %v, want %v wrapping the driver error", tc.err, got, tc.want)
			}
		})
	}
}
