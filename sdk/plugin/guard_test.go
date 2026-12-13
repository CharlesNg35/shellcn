package plugin

import (
	"errors"
	"fmt"
	"testing"
)

type refusal struct{}

func (refusal) Error() string { return "type the name to confirm" }

func TestCheckWritable(t *testing.T) {
	if err := CheckWritable(false); err != nil {
		t.Fatalf("writable connection refused: %v", err)
	}
	err := CheckWritable(true)
	if !errors.Is(err, ErrReadOnly) || !errors.Is(err, ErrForbidden) {
		t.Fatalf("CheckWritable(true) = %v, want a forbidden ErrReadOnly", err)
	}
}

func TestAuditResultFor(t *testing.T) {
	errNeedsConfirm := errors.New("needs confirmation")
	denied := []func(error) bool{ErrorIs(errNeedsConfirm), ErrorAs[refusal]}
	cases := []struct {
		name string
		err  error
		want AuditResult
	}{
		{"success", nil, AuditAllowed},
		{"read-only block", CheckWritable(true), AuditDenied},
		{"a wrapped forbidden", fmt.Errorf("%w: policy", ErrForbidden), AuditDenied},
		{"a matching sentinel", fmt.Errorf("run: %w", errNeedsConfirm), AuditDenied},
		{"a matching type", fmt.Errorf("run: %w", refusal{}), AuditDenied},
		{"anything else", ErrUnavailable, AuditError},
	}
	for _, tc := range cases {
		if got := AuditResultFor(tc.err, denied...); got != tc.want {
			t.Errorf("%s: AuditResultFor = %q, want %q", tc.name, got, tc.want)
		}
	}
	if got := AuditResultFor(errNeedsConfirm); got != AuditError {
		t.Errorf("without predicates a non-forbidden error is %q, want error", got)
	}
}
