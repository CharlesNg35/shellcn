package hostmonitor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func (r *Remote) Drives(ctx context.Context) ([]Row, error) {
	var out []Row
	return out, r.call(ctx, http.MethodGet, "/drives", nil, &out)
}

func (r *Remote) SignalProcess(ctx context.Context, req ProcessSignal) error {
	return r.call(ctx, http.MethodPost, "/processes/signal", req, nil)
}

func (r *Remote) ReniceProcess(ctx context.Context, req ProcessRenice) error {
	return r.call(ctx, http.MethodPost, "/processes/renice", req, nil)
}

func (r *Remote) ControlService(ctx context.Context, req ServiceControl) error {
	return r.call(ctx, http.MethodPost, "/services/control", req, nil)
}

func (r *Remote) ServiceJournal(ctx context.Context, q JournalQuery) (io.ReadCloser, error) {
	v := url.Values{"unit": {q.Unit}}
	if q.Tail > 0 {
		v.Set("tail", strconv.Itoa(q.Tail))
	}
	if q.Since != "" {
		v.Set("since", q.Since)
	}
	if q.Follow {
		v.Set("follow", "1")
	}
	resp, err := r.do(ctx, http.MethodGet, "/services/journal?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

func (r *Remote) call(ctx context.Context, method, path string, body, dst any) error {
	resp, err := r.do(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if dst == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

// do sends one request and turns an agent error reply back into the
// Controller error it stands for.
func (r *Remote) do(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, r.base+path, payload)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := r.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 400 {
		return resp, nil
	}
	defer func() { _ = resp.Body.Close() }()
	return nil, decodeAgentError(resp)
}

// agentError is the body the agent answers a failed control call with.
type agentError struct {
	Kind  string `json:"kind"`
	Error string `json:"error"`
}

var errorKinds = map[string]error{
	"invalid":     ErrInvalid,
	"gone":        ErrGone,
	"denied":      ErrDenied,
	"read_only":   ErrReadOnly,
	"unsupported": ErrUnsupported,
	"failed":      ErrFailed,
}

func errorKind(err error) (string, int) {
	switch {
	case errors.Is(err, ErrInvalid):
		return "invalid", http.StatusBadRequest
	case errors.Is(err, ErrGone):
		return "gone", http.StatusNotFound
	case errors.Is(err, ErrDenied):
		return "denied", http.StatusForbidden
	case errors.Is(err, ErrReadOnly):
		return "read_only", http.StatusForbidden
	case errors.Is(err, ErrUnsupported):
		return "unsupported", http.StatusNotImplemented
	default:
		return "failed", http.StatusConflict
	}
}

func decodeAgentError(resp *http.Response) error {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	var e agentError
	if json.Unmarshal(raw, &e) == nil && e.Kind != "" {
		kind, ok := errorKinds[e.Kind]
		if !ok {
			kind = ErrFailed
		}
		return fmt.Errorf("%w: %s", kind, strings.TrimPrefix(e.Error, kind.Error()+": "))
	}
	// An agent built before an endpoint existed answers with the mux's plain
	// 404 (or 405 for a path it only serves with GET).
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed {
		return ErrOldAgent
	}
	return fmt.Errorf("host monitor agent returned %s", resp.Status)
}
