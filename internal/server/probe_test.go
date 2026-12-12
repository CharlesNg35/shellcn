package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type fieldErrorBody struct {
	Error  string              `json:"error"`
	Fields []plugin.FieldError `json:"fields"`
}

func decodeFieldErrors(t *testing.T, resp apiResp) fieldErrorBody {
	t.Helper()
	var body fieldErrorBody
	if err := json.Unmarshal(resp.Body, &body); err != nil {
		t.Fatalf("decode %s: %v", resp.Body, err)
	}
	return body
}

func TestConnectionCreateReportsFieldErrors(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/connections", "op",
		strings.NewReader(`{"name":"x","protocol":"tester","config":{"host":"   "}}`))
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("status = %d (%s)", resp.Status, resp.Body)
	}
	body := decodeFieldErrors(t, resp)
	if len(body.Fields) != 1 || body.Fields[0].Path != "host" || body.Fields[0].Message != "Host is required." {
		t.Fatalf("fields = %#v", body.Fields)
	}
}

func TestProbeConfigAuthorizationAndValidation(t *testing.T) {
	h := newHarness(t)
	probe := func(user, body string) apiResp {
		return h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", user, strings.NewReader(body))
	}

	if resp := probe("viewer", `{"field":"host_key","config":{"host":"127.0.0.1"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("viewer probe: want 403, got %d (%s)", resp.Status, resp.Body)
	}
	if resp := probe("op", `{"field":"host","config":{"host":"127.0.0.1"}}`); resp.Status != http.StatusBadRequest {
		t.Fatalf("non-probe field: want 400, got %d (%s)", resp.Status, resp.Body)
	}
	resp := probe("op", `{"field":"host_key","config":{}}`)
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("missing host: want 400, got %d (%s)", resp.Status, resp.Body)
	}
	if body := decodeFieldErrors(t, resp); len(body.Fields) != 1 || body.Fields[0].Field != "host" {
		t.Fatalf("missing host fields = %#v", body.Fields)
	}
	if resp := probe("op", `{"field":"host_key","config":{"host":"127.0.0.1","port":1}}`); resp.Status != http.StatusServiceUnavailable {
		t.Fatalf("unreachable: want 503, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestProbeConfigRejectsOtherUsersAndMismatchedConnections(t *testing.T) {
	h := newHarness(t)
	probe := func(body string) apiResp {
		return h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", "op", strings.NewReader(body))
	}
	if resp := probe(`{"field":"host_key","connectionId":"c-ssh-view","config":{"host":"127.0.0.1"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("someone else's connection: want 403, got %d (%s)", resp.Status, resp.Body)
	}
	if resp := probe(`{"field":"host_key","connectionId":"c-op","config":{"host":"127.0.0.1"}}`); resp.Status != http.StatusForbidden {
		t.Fatalf("protocol mismatch: want 403, got %d (%s)", resp.Status, resp.Body)
	}
}

func TestProbeConfigHidesDialErrorsAndAuditsTarget(t *testing.T) {
	h := newHarness(t)
	resp := h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", "op",
		strings.NewReader(`{"field":"host_key","config":{"host":"127.0.0.1","port":1,"password":"pw"}}`))
	if resp.Status != http.StatusServiceUnavailable {
		t.Fatalf("unreachable: want 503, got %d (%s)", resp.Status, resp.Body)
	}
	body := string(resp.Body)
	for _, leak := range []string{"127.0.0.1", "refused", "dial", ":1"} {
		if strings.Contains(body, leak) {
			t.Fatalf("probe error leaks %q: %s", leak, body)
		}
	}
	rows, err := h.store.Audit.List(context.Background(), store.AuditFilter{Event: "connection.config.probe"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("probe audit rows = %d (%v)", len(rows), err)
	}
	params := rows[0].Params
	if params["host"] != "127.0.0.1" || params["port"] != "1" || params["field"] != "host_key" {
		t.Fatalf("audit params = %#v", params)
	}
	if _, ok := params["password"]; ok {
		t.Fatalf("audit params include a secret: %#v", params)
	}
}

func TestProbeConfigIsRateLimitedPerUser(t *testing.T) {
	h := newHarness(t)
	limited := 0
	for i := range 15 {
		resp := h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", "op",
			strings.NewReader(fmt.Sprintf(`{"field":"host_key","config":{"host":"127.0.0.1","port":%d}}`, i+1)))
		if resp.Status == http.StatusTooManyRequests {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("15 rapid probes were never rate limited")
	}
	if resp := h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", "op2",
		strings.NewReader(`{"field":"host_key","config":{}}`)); resp.Status == http.StatusTooManyRequests {
		t.Fatal("another user shares the probe budget")
	}
}

func TestProbeConfigRejectsOversizedBodies(t *testing.T) {
	h := newHarness(t)
	big := `{"field":"host_key","config":{"host":"` + strings.Repeat("a", 128<<10) + `"}}`
	resp := h.do(t, http.MethodPost, "/api/plugins/ssh/config/probe", "op", strings.NewReader(big))
	if resp.Status != http.StatusBadRequest && resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized probe: want 400/413, got %d", resp.Status)
	}
}

func TestConnectionSaveRejectsAnUnusableHostKeyPin(t *testing.T) {
	h := newHarness(t)
	create := func(pin string) apiResp {
		body, _ := json.Marshal(map[string]any{"name": "pin", "protocol": "ssh", "config": map[string]any{
			"host": "127.0.0.1", "user": "u", "auth": "password", "password": "p", "host_key": pin,
		}})
		return h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(string(body)))
	}
	for _, pin := range []string{"not a key", "@revoked * ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl", "SHA256:short"} {
		resp := create(pin)
		if resp.Status != http.StatusBadRequest {
			t.Fatalf("%q: status = %d (%s)", pin, resp.Status, resp.Body)
		}
		if body := decodeFieldErrors(t, resp); len(body.Fields) != 1 || body.Fields[0].Field != "host_key" || body.Fields[0].Message == "" {
			t.Fatalf("%q: fields = %#v (%s)", pin, body.Fields, resp.Body)
		}
	}
	if resp := create("SHA256:" + strings.Repeat("A", 43)); resp.Status != http.StatusCreated {
		t.Fatalf("valid fingerprint: status = %d (%s)", resp.Status, resp.Body)
	}
}
