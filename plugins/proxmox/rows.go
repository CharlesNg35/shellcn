package proxmox

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	pmox "github.com/luthermonson/go-proxmox"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func sess(rc *plugin.RequestContext) (*Session, error) {
	return Unwrap(rc.Session)
}

// list GETs a JSON array endpoint into rows.
func (s *Session) list(ctx context.Context, path string) ([]plugin.TableRow, error) {
	var out []plugin.TableRow
	if err := s.do(ctx, func(c *pmox.Client) error { return c.Get(ctx, path, &out) }); err != nil {
		return nil, mapErr(err)
	}
	return out, nil
}

// object GETs a single JSON object endpoint.
func (s *Session) object(ctx context.Context, path string) (plugin.TableRow, error) {
	var out plugin.TableRow
	if err := s.do(ctx, func(c *pmox.Client) error { return c.Get(ctx, path, &out) }); err != nil {
		return nil, mapErr(err)
	}
	return out, nil
}

func (s *Session) post(ctx context.Context, path string, body any) error {
	return mapErr(s.do(ctx, func(c *pmox.Client) error { return c.Post(ctx, path, body, nil) }))
}

func (s *Session) del(ctx context.Context, path string) error {
	return mapErr(s.do(ctx, func(c *pmox.Client) error { return c.Delete(ctx, path, nil) }))
}

// mapErr translates go-proxmox sentinels into the core's sentinel errors so the
// server boundary renders the right status code.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, pmox.ErrNotFound):
		return fmt.Errorf("%w: %w", plugin.ErrNotFound, err)
	case errors.Is(err, pmox.ErrNotAuthorized):
		return fmt.Errorf("%w: %w", plugin.ErrForbidden, err)
	case errors.Is(err, pmox.ErrTimeout):
		return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	case strings.HasPrefix(err.Error(), "bad request:"):
		return fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err)
	default:
		// %v: a failed re-login carries ErrUnauthorized, which would answer
		// 401 for an upstream credential the person cannot fix by signing in.
		return fmt.Errorf("%w: proxmox api: %v", plugin.ErrUnavailable, err) //nolint:errorlint // mapErr default: an unclassified API failure is unavailable, not its cause's status
	}
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case nil:
		return ""
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return fmt.Sprint(t)
	}
}

// haState renders PVE's "ha" object ({"managed":0|1}, optional "state"/"hastate")
// as a human string instead of the raw map.
func haState(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if s := strings.TrimSpace(str(t["hastate"])); s != "" {
			return s
		}
		if s := strings.TrimSpace(str(t["state"])); s != "" {
			return s
		}
		if rowBool(t["managed"]) {
			return "managed"
		}
		return ""
	default:
		return ""
	}
}

func bodyString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		if t == math.Trunc(t) {
			return strconv.FormatInt(int64(t), 10)
		}
	}
	return strings.TrimSpace(str(v))
}

func rowBool(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case float64:
		return t != 0
	case int:
		return t != 0
	case int64:
		return t != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}

func numFloat(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int64:
		return float64(t)
	case int:
		return float64(t)
	case string:
		f, _ := strconv.ParseFloat(t, 64)
		return f
	default:
		return 0
	}
}

func numInt(v any) int64 { return int64(numFloat(v)) }

func round1(f float64) float64 { return math.Round(f*10) / 10 }

func ptr[T any](v T) *T { return &v }

// nextIDRetry is how long a refused /cluster/nextid is not asked again.
const nextIDRetry = 5 * time.Minute

// nextVMID is the cluster's next free VMID, or "" when the token may not ask:
// it only adds a suggestion.
func (s *Session) nextVMID(ctx context.Context) string {
	if at := s.nextIDRefusedAt.Load(); at != 0 && time.Since(time.Unix(0, at)) < nextIDRetry {
		return ""
	}
	var out any
	if err := s.do(ctx, func(c *pmox.Client) error { return c.Get(ctx, "/cluster/nextid", &out) }); err != nil {
		// do already retried with a fresh ticket, so a refusal now is the
		// user's permissions, not an expired login.
		if errors.Is(err, pmox.ErrNotAuthorized) {
			s.nextIDRefusedAt.Store(time.Now().UnixNano())
		}
		return ""
	}
	if id := fmt.Sprint(out); validVMID(id) {
		return id
	}
	return ""
}
