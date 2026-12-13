package redis

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type replyError string

func (e replyError) Error() string { return string(e) }
func (replyError) RedisError()     {}

func TestConnectErrorSeparatesRejectedLoginsFromTransport(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"wrong password", replyError("WRONGPASS invalid username-password pair"), plugin.ErrUnauthorized},
		{"no auth", replyError("NOAUTH Authentication required."), plugin.ErrUnauthorized},
		{"other reply", replyError("LOADING Redis is loading the dataset in memory"), plugin.ErrUnavailable},
		{"transport", errors.New("dial tcp 127.0.0.1:1: connect: connection refused"), plugin.ErrUnavailable},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := connectError("Redis ping", tc.err)
			if !errors.Is(got, tc.want) || !errors.Is(got, tc.err) {
				t.Fatalf("connectError(%v) = %v, want %v wrapping the client error", tc.err, got, tc.want)
			}
		})
	}
}
