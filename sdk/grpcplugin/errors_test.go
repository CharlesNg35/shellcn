package grpcplugin

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestEveryErrorClassRoundTrips(t *testing.T) {
	for _, c := range errorClasses {
		sent := fmt.Errorf("%w: boom", c.err)
		got := ErrorFromStatus(StatusFromError(sent))
		if !errors.Is(got, c.err) {
			t.Errorf("%s: decoded %v does not match its class", c.kind, got)
		}
		if got.Error() != sent.Error() {
			t.Errorf("%s: message %q, want %q", c.kind, got.Error(), sent.Error())
		}
		for _, other := range errorClasses {
			if other.kind != c.kind && errors.Is(got, other.err) && !errors.Is(c.err, other.err) {
				t.Errorf("%s: decoded error also matches %s", c.kind, other.kind)
			}
		}
	}
}

func TestErrorClassesAreUnique(t *testing.T) {
	kinds := map[string]bool{}
	general := map[string]errorClass{}
	for _, c := range errorClasses {
		if kinds[c.kind] {
			t.Fatalf("class %s is listed twice", c.kind)
		}
		kinds[c.kind] = true
		first, shared := general[c.code.String()]
		if !shared {
			general[c.code.String()] = c
			continue
		}
		if !errors.Is(c.err, first.err) {
			t.Fatalf("class %s shares code %s with %s without refining it; the round trip would be ambiguous", c.kind, c.code, first.kind)
		}
	}
}

func TestAStatusWithoutDetailDecodesToTheGeneralClass(t *testing.T) {
	got := ErrorFromStatus(status.Error(codes.Unavailable, "plugin process exited"))
	if !errors.Is(got, plugin.ErrUnavailable) || errors.Is(got, plugin.ErrAgentUnavailable) {
		t.Fatalf("decoded %v, want plain unavailable", got)
	}
}

func TestValidationErrorKeepsFieldErrors(t *testing.T) {
	sent := &plugin.ValidationError{Fields: []plugin.FieldError{{Field: "port", Path: "port", Message: "out of range"}}}
	got := ErrorFromStatus(StatusFromError(fmt.Errorf("connect: %w", sent)))
	if !errors.Is(got, plugin.ErrInvalidInput) {
		t.Fatalf("decoded %v is not invalid input", got)
	}
	fields := plugin.FieldErrorsFrom(got)
	if len(fields) != 1 || fields[0].Field != "port" || fields[0].Message != "out of range" {
		t.Fatalf("field errors = %+v", fields)
	}
}

func TestUntrustedErrorKeepsChallenge(t *testing.T) {
	sent := &plugin.UntrustedError{Challenge: plugin.TrustChallenge{Field: "tls_fingerprint", Value: "AB:CD", Kind: "certificate"}}
	got := ErrorFromStatus(StatusFromError(sent))
	var ue *plugin.UntrustedError
	if !errors.As(got, &ue) || ue.Challenge.Field != "tls_fingerprint" || ue.Challenge.Value != "AB:CD" {
		t.Fatalf("decoded %v lost the trust challenge", got)
	}
	if !errors.Is(got, plugin.ErrUnauthorized) {
		t.Fatal("untrusted error must still classify as unauthorized")
	}
}

func TestUnclassifiedErrorStaysUntyped(t *testing.T) {
	got := ErrorFromStatus(StatusFromError(errors.New("driver exploded")))
	for _, c := range errorClasses {
		if errors.Is(got, c.err) {
			t.Fatalf("an unexpected fault decoded as %s", c.kind)
		}
	}
	if got.Error() != "driver exploded" {
		t.Fatalf("message = %q", got.Error())
	}
}

func TestContextErrorsKeepTheirMeaning(t *testing.T) {
	if !errors.Is(ErrorFromStatus(StatusFromError(context.DeadlineExceeded)), context.DeadlineExceeded) {
		t.Fatal("deadline lost")
	}
	if !errors.Is(ErrorFromStatus(StatusFromError(context.Canceled)), context.Canceled) {
		t.Fatal("cancel lost")
	}
}
