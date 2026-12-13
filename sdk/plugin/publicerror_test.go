package plugin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestPublicError(t *testing.T) {
	own := errors.New("duplicate key")
	shown := map[error]string{
		fmt.Errorf("%w: name is required", ErrInvalidInput): "name is required",
		fmt.Errorf("%w: agent offline", ErrUnavailable):     "agent offline",
		fmt.Errorf("insert: %w", own):                       "insert: duplicate key",
		context.Canceled:                                    "context canceled",
		ErrNeedsConfirmation:                                "statement requires confirmation",
	}
	for err, want := range shown {
		if msg, ref := PublicError(err, func(e error) bool { return errors.Is(e, own) }); msg != want || ref != "" {
			t.Errorf("PublicError(%v) = %q %q, want %q", err, msg, ref, want)
		}
	}
	for err, status := range map[error]string{
		errors.New("dial tcp 10.0.4.7:5432: password authentication failed"): "Internal Server Error",
		context.DeadlineExceeded: "Gateway Timeout",
	} {
		msg, ref := PublicError(err, nil)
		if len(ref) != 16 || msg != status+" (ref "+ref+")" || strings.Contains(msg, "10.0.4.7") {
			t.Errorf("PublicError(%v) = %q %q", err, msg, ref)
		}
	}
}
