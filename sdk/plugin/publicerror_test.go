package plugin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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

// The resolver a failed lookup names is the host's own, so no client-facing
// text carries it, even once the cause is flattened into a string.
func TestClientTextDropsTheResolverAddress(t *testing.T) {
	for raw, want := range map[string]string{
		"dial tcp: lookup db.internal on 10.0.0.2:53: no such host":                                     "dial tcp: lookup db.internal: no such host",
		"lookup db.internal on [fd00::53]:53: server misbehaving":                                       "lookup db.internal: server misbehaving",
		"lookup api.example.com on resolver.lan:53: i/o timeout; retrying":                              "lookup api.example.com: i/o timeout; retrying",
		"lookup db.internal: no such host":                                                              "lookup db.internal: no such host",
		"lookup nope.invalid: dial udp 185.12.64.1:53: i/o timeout":                                     "lookup nope.invalid: i/o timeout",
		"lookup db on 127.0.0.11:53: read udp 172.17.0.3:39283->127.0.0.11:53: i/o timeout":             "lookup db: i/o timeout",
		"lookup db on [fe80::1%eth0]:53: write udp [fe80::2%eth0]:5353->[fe80::1%eth0]:53: i/o timeout": "lookup db: i/o timeout",
		"lookup db on resolver_1.lan:53: no such host":                                                  "lookup db: no such host",
		"lookup a on 10.0.0.2:53: no such host; lookup b: dial tcp6 [::1]:53: refused":                  "lookup a: no such host; lookup b: refused",
		"ERR dial tcp 10.1.2.3:5432: connection refused":                                                "ERR dial tcp 10.1.2.3:5432: connection refused",
	} {
		err := fmt.Errorf("%w: %s", ErrUnavailable, raw)
		if got := UserMessage(err); got != want {
			t.Errorf("UserMessage(%q) = %q, want %q", raw, got, want)
		}
		if got, _ := PublicError(err, nil); got != want {
			t.Errorf("PublicError(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestClassifiedCancelIsUnavailable(t *testing.T) {
	err := fmt.Errorf("%w: session closed: %w", ErrUnavailable, context.Canceled)
	if got := errorStatus(err); got != http.StatusServiceUnavailable {
		t.Fatalf("errorStatus = %d, want %d", got, http.StatusServiceUnavailable)
	}
	if got := errorStatus(fmt.Errorf("read: %w", context.Canceled)); got != 499 {
		t.Fatalf("a bare cancellation: errorStatus = %d, want 499", got)
	}
}
