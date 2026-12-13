package sqldb

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type fakeDriverError struct{ code string }

func (e *fakeDriverError) Error() string { return "driver " + e.code }

func TestDriverErrorExposesOnlyTheDriverError(t *testing.T) {
	driver := &fakeDriverError{code: "42P01"}
	err := DriverError(plugin.ErrUnavailable, fmt.Errorf("query: %w: %w", driver, context.DeadlineExceeded), driver)
	if !errors.Is(err, plugin.ErrUnavailable) {
		t.Error("the sentinel is not reachable")
	}
	var got *fakeDriverError
	if !errors.As(err, &got) || got.code != "42P01" {
		t.Error("the driver error is not reachable")
	}
	if errors.Is(err, context.DeadlineExceeded) {
		t.Error("the context error leaked into the chain")
	}
	if want := "unavailable: query: driver 42P01: context deadline exceeded"; err.Error() != want {
		t.Errorf("message %q, want %q", err.Error(), want)
	}
}
