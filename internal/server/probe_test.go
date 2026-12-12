package server_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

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
