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
		{fmt.Errorf("%w: collection users not found", ErrNotFound), "collection users not found"},
		{fmt.Errorf("%w: no such key", ErrNotFound), "no such key"},
		{fmt.Errorf("%w: index orders already exists", ErrAlreadyExists), "index orders already exists"},
		{fmt.Errorf("%w: unsupported codec zstd", ErrNotSupported), "unsupported codec zstd"},
		{fmt.Errorf("%w: database is in use", ErrConflict), "database is in use"},
		{fmt.Errorf("%w: %w", ErrUnavailable, fmt.Errorf("%w: role admin does not exist", ErrNotFound)), "role admin does not exist"},
		{errors.New("not found: no such key"), "not found: no such key"},
		{fmt.Errorf("%w: table exists_log", ErrAlreadyExists), "already exists: table exists_log"},
		{fmt.Errorf("%w: column \"exists\"", ErrAlreadyExists), `already exists: column "exists"`},
		{fmt.Errorf("%w: user unknown_user", ErrNotFound), "not found: user unknown_user"},
		{fmt.Errorf("%w: schema \"unknown\"", ErrNotFound), `not found: schema "unknown"`},
		{fmt.Errorf("%w: key no such_thing", ErrNotFound), "not found: key no such_thing"},
		{fmt.Errorf("%w: role admin in user scope", ErrConflict), "conflict: role admin in user scope"},
		{fmt.Errorf("%w: plugin already_loaded", ErrConflict), "conflict: plugin already_loaded"},
		{fmt.Errorf("%w: feature unsupported_x", ErrNotSupported), "not supported: feature unsupported_x"},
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
