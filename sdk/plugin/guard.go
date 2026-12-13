package plugin

import (
	"errors"
	"fmt"
)

// ErrReadOnly is the forbidden error a write route returns on a connection
// configured read-only.
var ErrReadOnly = fmt.Errorf("%w: read-only mode blocks write operations", ErrForbidden)

// CheckWritable returns ErrReadOnly when the connection is read-only.
func CheckWritable(readOnly bool) error {
	if readOnly {
		return ErrReadOnly
	}
	return nil
}

// AuditResultFor is the audit result of an operation that ended with err:
// allowed for nil, denied for a forbidden error or one any denied predicate
// matches (a refused confirmation, a policy block), error otherwise.
func AuditResultFor(err error, denied ...func(error) bool) AuditResult {
	if err == nil {
		return AuditAllowed
	}
	if errors.Is(err, ErrForbidden) {
		return AuditDenied
	}
	for _, match := range denied {
		if match(err) {
			return AuditDenied
		}
	}
	return AuditError
}

// ErrorIs matches errors that wrap any of targets.
func ErrorIs(targets ...error) func(error) bool {
	return func(err error) bool {
		for _, target := range targets {
			if errors.Is(err, target) {
				return true
			}
		}
		return false
	}
}

// ErrorAs matches errors whose tree holds an E.
func ErrorAs[E error](err error) bool {
	_, ok := errors.AsType[E](err)
	return ok
}
