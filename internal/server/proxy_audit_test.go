package server_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const proxyAuditSummaryPathsForTest = 50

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

// A proxied page's static assets are summarized with a count per distinct
// path, while every other request — navigations, API reads, writes and method
// overrides — keeps its own row.
func TestProxiedAssetsAreSummarizedAndEveryOtherRequestKeepsItsRow(t *testing.T) {
	h := newHarness(t)
	resp, client := h.openProxy(t, "op", "c-op", "/app/index.html")
	if resp.Status != http.StatusOK {
		t.Fatalf("open: %d %s", resp.Status, resp.Body)
	}
	base := h.proxy.URL + "/api/connections/c-op/proxy/app/"
	get := func(path string, header ...string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i+1 < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		if r := send(t, client, req); r.Status != http.StatusOK {
			t.Fatalf("GET %s: %d", path, r.Status)
		}
	}
	get("static/app.css")
	get("admin/users/export.csv")
	get("admin/delete?id=7&token=hunter2")
	get("secrets/download")
	for i := range 52 {
		get("asset-"+strconv.Itoa(i)+".js?token=hunter2", "Sec-Fetch-Dest", "script")
	}
	get("static/app.css")
	get("static/run.js", "X-HTTP-Method-Override", "DELETE")
	get("api/report.png", "Sec-Fetch-Dest", "empty")
	if r := fetch(t, client, http.MethodPost, base+"api/items"); r.Status != http.StatusOK {
		t.Fatalf("post: %d", r.Status)
	}

	own := map[string]map[string]string{}
	for _, r := range proxyAuditRows(t, h) {
		if r.Params["method"] == "assets" {
			t.Fatalf("a summary was written before its window ended: %+v", r.Params)
		}
		own[r.Params["method"]+" "+r.Params["path"]] = r.Params
	}
	for _, want := range []string{"GET /app/index.html", "GET /app/admin/users/export.csv", "GET /app/admin/delete", "GET /app/secrets/download", "GET /app/static/run.js", "GET /app/api/report.png", "POST /app/api/items"} {
		if own[want] == nil {
			t.Errorf("no row of its own for %s; rows %v", want, own)
		}
	}
	if q := own["GET /app/admin/delete"]["query"]; q != "id,token" {
		t.Errorf("query names = %q, want id,token", q)
	}
	if o := own["GET /app/static/run.js"]["method_override"]; o != "DELETE" {
		t.Errorf("method override = %q, want DELETE", o)
	}

	h.srv.FlushAudit()
	var summary map[string]string
	for _, r := range proxyAuditRows(t, h) {
		if r.Params["method"] == "assets" {
			if summary != nil {
				t.Fatalf("two summaries for one window: %+v and %+v", summary, r.Params)
			}
			summary = r.Params
		}
	}
	if summary == nil || summary["requests"] != "54" || summary["other_paths_requests"] != "3" {
		t.Fatalf("summary: %+v", summary)
	}
	var paths []struct {
		Path  string `json:"path"`
		Count int    `json:"count"`
	}
	if err := json.Unmarshal([]byte(summary["paths"]), &paths); err != nil || len(paths) != proxyAuditSummaryPathsForTest {
		t.Fatalf("paths: %v %s", err, summary["paths"])
	}
	counts := map[string]int{}
	for _, p := range paths {
		counts[p.Path] = p.Count
	}
	if counts["/app/static/app.css"] != 2 || counts["/app/asset-0.js"] != 1 {
		t.Fatalf("per-path counts: %v", counts)
	}
	for _, r := range proxyAuditRows(t, h) {
		for _, v := range r.Params {
			if strings.Contains(v, "hunter2") || len([]rune(v)) > 4096 {
				t.Fatalf("a query value or an unbounded value reached the audit: %+v", r.Params)
			}
		}
	}

	get("late.css")
	late := 0
	for _, r := range proxyAuditRows(t, h) {
		if r.Params["method"] == "assets" && strings.Contains(r.Params["paths"], "/app/late.css") {
			late++
		}
	}
	if late != 1 {
		t.Fatalf("an asset fetched after the flush must be recorded at once, got %d rows", late)
	}
}
