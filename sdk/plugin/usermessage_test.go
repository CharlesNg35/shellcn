package plugin

import (
	"errors"
	"fmt"
	"testing"
)

func TestUserMessageDropsSentinelPrefixes(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{fmt.Errorf("%w: ERROR: relation does not exist", ErrUnavailable), "ERROR: relation does not exist"},
		{fmt.Errorf("%w: %w", ErrForbidden, fmt.Errorf("%w: nested", ErrInvalidInput)), "nested"},
		{ErrNotFound, "not found"},
		{fmt.Errorf("%w: protocol %q", ErrNotFound, "x"), `not found: protocol "x"`},
		{fmt.Errorf("%w: %w", ErrUnavailable, fmt.Errorf("%w: version 1.2", ErrNotSupported)), "not supported: version 1.2"},
		{errors.New("unavailable: but not wrapped"), "unavailable: but not wrapped"},
		{nil, ""},
	}
	for _, c := range cases {
		if got := UserMessage(c.err); got != c.want {
			t.Fatalf("UserMessage(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}
