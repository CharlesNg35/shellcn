package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
)

// ErrNeedsConfirmation holds a query back until the user confirms it; the
// query editor then asks with the policy's ConfirmMessage and resends it.
var ErrNeedsConfirmation = errors.New("statement requires confirmation")

// InvalidQueryRequest is the error a query stream answers a frame it cannot
// decode with.
const InvalidQueryRequest = "Invalid query request."

// QueryPolicy is what a connection lets its query console run unreviewed.
type QueryPolicy struct {
	ReadOnly       bool
	RequireConfirm bool
	ConfirmMessage string
	// Writes reports whether a query changes anything; read-only mode
	// blocks those. With ReadOnly set and Writes nil, every query counts as
	// a write and is refused: the policy fails closed.
	Writes func(query string) bool
	// NeedsReview reports whether a query needs confirming first. Nil falls
	// back to Writes; with RequireConfirm set and neither given, every query
	// needs confirming.
	NeedsReview func(query string) bool
}

// Check returns ErrReadOnly for a write on a read-only connection and
// ErrNeedsConfirmation for an unconfirmed query that needs review. A policy
// that asks for ReadOnly or RequireConfirm without a classifier treats every
// query as a write or as needing review.
func (p QueryPolicy) Check(query string, confirmed bool) error {
	if p.ReadOnly && (p.Writes == nil || p.Writes(query)) {
		return ErrReadOnly
	}
	review := p.NeedsReview
	if review == nil {
		review = p.Writes
	}
	if p.RequireConfirm && !confirmed && (review == nil || review(query)) {
		return ErrNeedsConfirmation
	}
	return nil
}

// QueryStream serves a query-editor WebSocket: each JSON frame is one Req,
// answered by one frame. Every request is checked against Policy, run and
// audited; a failure is answered as {"error", "requestId",
// "requiresConfirmation", "confirmMessage"} plus ErrorFields.
type QueryStream[Req any] struct {
	Policy QueryPolicy
	// Query is the text and confirmation flag Policy judges; nil skips the
	// policy, for a Run that checks it per statement itself.
	Query func(Req) (text string, confirmed bool)
	Run   func(ctx context.Context, req Req) (any, error)
	// AuditParams describe a request in the audit trail; nil records the
	// query text.
	AuditParams func(req Req, result any, err error) map[string]string
	// ErrorFields adds fields to a failure frame, e.g. where the error is.
	ErrorFields func(req Req, err error) map[string]any
	// Denied marks more errors as denied in the audit trail; forbidden and
	// unconfirmed requests always are.
	Denied []func(error) bool
}

// Serve answers requests until the client leaves. A frame that is not JSON
// is answered once and ends the stream, because the decoder cannot find the
// next frame after it; well-formed JSON of the wrong shape is answered and
// skipped.
func (s QueryStream[Req]) Serve(rc *RequestContext, client ClientStream) error {
	dec := json.NewDecoder(client)
	enc := json.NewEncoder(client)
	for {
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			if client.Context().Err() != nil || errors.Is(err, io.EOF) {
				return nil
			}
			_ = enc.Encode(map[string]any{"error": InvalidQueryRequest})
			return nil
		}
		var id struct {
			RequestID string `json:"requestId"`
		}
		_ = json.Unmarshal(raw, &id)
		var req Req
		if err := json.Unmarshal(raw, &req); err != nil {
			if err := enc.Encode(map[string]any{"error": InvalidQueryRequest, "requestId": id.RequestID}); err != nil {
				return err
			}
			continue
		}
		result, err := s.handle(client.Context(), req)
		rc.Audit(AuditResultFor(err, append([]func(error) bool{ErrorIs(ErrNeedsConfirmation)}, s.Denied...)...), s.auditParams(req, result, err), err)
		if err != nil {
			result = s.failure(id.RequestID, req, err)
		}
		if err := enc.Encode(result); err != nil {
			return err
		}
	}
}

func (s QueryStream[Req]) handle(ctx context.Context, req Req) (any, error) {
	if s.Query != nil {
		text, confirmed := s.Query(req)
		if err := s.Policy.Check(text, confirmed); err != nil {
			return nil, err
		}
	}
	if s.Run == nil {
		return nil, fmt.Errorf("%w: this console runs nothing", ErrNotSupported)
	}
	return s.Run(ctx, req)
}

func (s QueryStream[Req]) auditParams(req Req, result any, err error) map[string]string {
	if s.AuditParams != nil {
		return s.AuditParams(req, result, err)
	}
	params := map[string]string{}
	if s.Query != nil {
		params["query"], _ = s.Query(req)
	}
	return params
}

func (s QueryStream[Req]) failure(requestID string, req Req, err error) map[string]any {
	frame := map[string]any{"error": UserMessage(err)}
	if s.ErrorFields != nil {
		maps.Copy(frame, s.ErrorFields(req, err))
	}
	if requestID != "" {
		frame["requestId"] = requestID
	}
	if errors.Is(err, ErrNeedsConfirmation) {
		frame["requiresConfirmation"] = true
		if s.Policy.ConfirmMessage != "" {
			frame["confirmMessage"] = s.Policy.ConfirmMessage
		}
	}
	return frame
}
