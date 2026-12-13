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
		{fmt.Errorf("%w: %w", ErrAgentUnavailable, errors.New("session shutdown")), AgentOfflineMessage},
		{nil, ""},
	}
	for _, c := range cases {
		if got := UserMessage(c.err); got != c.want {
			t.Fatalf("UserMessage(%v) = %q, want %q", c.err, got, c.want)
		}
	}
}

func TestUserMessageShowsAnExplainedSentenceAlone(t *testing.T) {
	err := Explain(ErrNotFound, "Session %d has already ended.", 42)
	if !errors.Is(err, ErrNotFound) {
		t.Fatal("Explain lost its kind")
	}
	if got := UserMessage(err); got != "Session 42 has already ended." {
		t.Fatalf("UserMessage = %q", got)
	}
	if got := UserMessage(fmt.Errorf("%w: %w", ErrUnavailable, err)); got != "Session 42 has already ended." {
		t.Fatalf("under a classifying prefix: %q", got)
	}
	if got := UserMessage(fmt.Errorf("terminate: %w", err)); got != "terminate: not found: Session 42 has already ended." {
		t.Fatalf("added context is kept: %q", got)
	}
}
