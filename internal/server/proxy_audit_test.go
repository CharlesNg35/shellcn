package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"testing"
)

type proxyAuditRow struct {
	Params map[string]string `json:"params"`
}

func proxyAuditRows(t *testing.T, h *harness) []proxyAuditRow {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/admin/users/op/audit?event="+url.QueryEscape("connection.proxy"), "admin", nil)
	var page struct {
		Items []proxyAuditRow `json:"items"`
	}
	if resp.Status != http.StatusOK || json.Unmarshal(resp.Body, &page) != nil {
		t.Fatalf("audit: %d %s", resp.Status, resp.Body)
	}
	return page.Items
}

// A proxied page loads many assets; they are summarized, not one row each,
// while a write is still recorded on its own.
func TestProxiedAssetsAreSummarizedAndWritesKeepTheirRows(t *testing.T) {
	h := newHarness(t)
	resp, client := h.openProxy(t, "op", "c-op", "/app/index.html")
	if resp.Status != http.StatusOK {
		t.Fatalf("open: %d %s", resp.Status, resp.Body)
	}
	base := h.proxy.URL + "/api/connections/c-op/proxy/app/"
	for i := range 50 {
		if r := fetch(t, client, http.MethodGet, base+"asset-"+strconv.Itoa(i)+".js?token=hunter2"); r.Status != http.StatusOK {
			t.Fatalf("asset: %d", r.Status)
		}
	}
	if r := fetch(t, client, http.MethodPost, base+"api/items"); r.Status != http.StatusOK {
		t.Fatalf("post: %d", r.Status)
	}

	rows := proxyAuditRows(t, h)
	if len(rows) != 2 {
		t.Fatalf("want the first request and the write as rows, got %d: %+v", len(rows), rows)
	}
	seen := map[string]bool{}
	for _, r := range rows {
		seen[r.Params["method"]+" "+r.Params["path"]] = true
	}
	if !seen["GET /app/index.html"] || !seen["POST /app/api/items"] {
		t.Fatalf("rows: %+v", rows)
	}

	h.srv.BeginShutdown()
	rows = proxyAuditRows(t, h)
	var summary map[string]string
	for _, r := range rows {
		if r.Params["requests"] != "" {
			summary = r.Params
		}
	}
	if summary == nil || summary["requests"] != "50" || summary["first_path"] != "/app/asset-0.js" || summary["last_path"] != "/app/asset-49.js" {
		t.Fatalf("summary: %+v (rows %+v)", summary, rows)
	}
	for _, r := range rows {
		for _, v := range r.Params {
			if v == "hunter2" || len(v) > 300 {
				t.Fatalf("a query value or an unbounded path reached the audit: %+v", r.Params)
			}
		}
	}
}
