package grpcplugin

import (
	"context"
	"encoding/json"
	"errors"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/charlesng35/shellcn/sdk/gen/pluginv1"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// errorClass is one typed error's wire form. kind travels in an ErrorDetail and
// is what the receiving side trusts; code is the closest gRPC code, used when a
// status carries no detail (one raised by gRPC itself).
type errorClass struct {
	kind string
	code codes.Code
	err  error
}

// errorClasses is the single mapping between typed errors and the wire, used in
// both directions. Every kind appears once. A class that refines another (its
// error wraps the other's) follows it and shares its code: the encoder picks
// the last class an error matches and the kind carries the refinement, while
// a status with no detail decodes to the first, general class.
var errorClasses = []errorClass{
	{"canceled", codes.Canceled, context.Canceled},
	{"deadline_exceeded", codes.DeadlineExceeded, context.DeadlineExceeded},
	{"invalid_input", codes.InvalidArgument, plugin.ErrInvalidInput},
	{"not_found", codes.NotFound, plugin.ErrNotFound},
	{"unauthorized", codes.Unauthenticated, plugin.ErrUnauthorized},
	{"forbidden", codes.PermissionDenied, plugin.ErrForbidden},
	{"already_exists", codes.AlreadyExists, plugin.ErrAlreadyExists},
	{"conflict", codes.FailedPrecondition, plugin.ErrConflict},
	{"unavailable", codes.Unavailable, plugin.ErrUnavailable},
	{"agent_unavailable", codes.Unavailable, plugin.ErrAgentUnavailable},
	{"not_supported", codes.Unimplemented, plugin.ErrNotSupported},
	{"too_large", codes.ResourceExhausted, plugin.ErrTooLarge},
}

// StatusFromError encodes err as a gRPC status that keeps its class, its
// message, and the per-field errors or trust challenge it carries.
func StatusFromError(err error) error {
	return statusWithAudit(err, nil)
}

// statusWithAudit is StatusFromError carrying a failed route's audit detail,
// so the gateway records what the request asked for on the error too.
func statusWithAudit(err error, audit map[string]string) error {
	if err == nil {
		return nil
	}
	detail := &pluginv1.ErrorDetail{AuditDetail: audit}
	code := codes.Unknown
	for _, c := range errorClasses {
		if errors.Is(err, c.err) {
			detail.Kind, code = c.kind, c.code
		}
	}
	var ve *plugin.ValidationError
	if errors.As(err, &ve) {
		detail.FieldErrorsJson, _ = json.Marshal(ve.Fields)
	}
	var ue *plugin.UntrustedError
	if errors.As(err, &ue) {
		detail.TrustJson, _ = json.Marshal(ue.Challenge)
	}
	st := status.New(code, err.Error())
	if detail.Kind == "" && len(audit) == 0 {
		return st.Err()
	}
	if withDetail, derr := st.WithDetails(detail); derr == nil {
		st = withDetail
	}
	return st.Err()
}

// ErrorFromStatus decodes a gRPC error into the typed error it was encoded
// from, so the receiving side handles it exactly as an in-process error. A
// status with no class (an unexpected fault) stays an untyped error.
func ErrorFromStatus(err error) error {
	if err == nil {
		return nil
	}
	st, ok := status.FromError(err)
	if !ok {
		return err
	}
	var detail *pluginv1.ErrorDetail
	for _, d := range st.Details() {
		if ed, ok := d.(*pluginv1.ErrorDetail); ok {
			detail = ed
			break
		}
	}
	class, ok := classOf(detail, st.Code())
	if !ok {
		return errors.New(st.Message())
	}
	cause := class.err
	if raw := detail.GetFieldErrorsJson(); len(raw) > 0 {
		var fields []plugin.FieldError
		if json.Unmarshal(raw, &fields) == nil && len(fields) > 0 {
			cause = &plugin.ValidationError{Fields: fields}
		}
	}
	if raw := detail.GetTrustJson(); len(raw) > 0 {
		var challenge plugin.TrustChallenge
		if json.Unmarshal(raw, &challenge) == nil {
			cause = &plugin.UntrustedError{Challenge: challenge}
		}
	}
	return &remoteError{msg: st.Message(), cause: cause}
}

// AuditDetailFromStatus returns the audit detail a failed external route sent
// with its error, or nil.
func AuditDetailFromStatus(err error) map[string]string {
	st, ok := status.FromError(err)
	if !ok {
		return nil
	}
	for _, d := range st.Details() {
		if ed, ok := d.(*pluginv1.ErrorDetail); ok {
			return ed.GetAuditDetail()
		}
	}
	return nil
}

func classOf(detail *pluginv1.ErrorDetail, code codes.Code) (errorClass, bool) {
	if kind := detail.GetKind(); kind != "" {
		for _, c := range errorClasses {
			if c.kind == kind {
				return c, true
			}
		}
	}
	for _, c := range errorClasses {
		if c.code == code {
			return c, true
		}
	}
	return errorClass{}, false
}

// remoteError is a decoded typed error. Its text is the sender's message,
// unchanged, so prefixes are not doubled and UserMessage trims them as for an
// in-process error.
type remoteError struct {
	msg   string
	cause error
}

func (e *remoteError) Error() string { return e.msg }
func (e *remoteError) Unwrap() error { return e.cause }
