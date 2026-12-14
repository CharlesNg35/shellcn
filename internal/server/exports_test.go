package server_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/server"
	"github.com/charlesng35/shellcn/internal/store"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const exportRows = 2*plugin.MaxPageLimit + 17

type exportPlugin struct{}

// onLaterPage runs when a list route serves any page after the first.
var onLaterPage func()

func (exportPlugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion: plugin.CurrentAPIVersion, Name: "exporter", Version: "0", Title: "Exporter", Category: plugin.CategoryOther,
		Layout: plugin.LayoutTabs, SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Tabs: []plugin.Panel{{Key: "rows", Label: "Rows", Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "exporter.cursor"}}},
	}
}

func exportRow(i int) map[string]any {
	return map[string]any{"id": i, "name": "row " + strconv.Itoa(i), "password": "hunter" + strconv.Itoa(i), plugin.RowRef: "ref"}
}

// listing serves the rows the way one kind of list route pages them: by
// cursor, by offset with a total, or all at once.
func listing(mode string) func(rc *plugin.RequestContext) (any, error) {
	return func(rc *plugin.RequestContext) (any, error) {
		page, err := rc.Page()
		if err != nil {
			return nil, err
		}
		from, _ := strconv.Atoi(page.Cursor)
		to := min(from+page.Limit, exportRows)
		if mode == "all" {
			from, to = 0, exportRows
		}
		out := plugin.Page[map[string]any]{Items: []map[string]any{}}
		for i := from; i < to; i++ {
			out.Items = append(out.Items, exportRow(i))
		}
		switch mode {
		case "cursor":
			if to < exportRows {
				out.NextCursor = strconv.Itoa(to)
			}
		case "offset":
			total := exportRows
			out.Total = &total
		}
		return out, nil
	}
}

func (exportPlugin) Routes() []plugin.Route {
	var routes []plugin.Route
	for _, mode := range []string{"cursor", "offset", "all"} {
		routes = append(routes, plugin.Route{
			ID: "exporter." + mode, Method: plugin.MethodGet, Path: "/" + mode, Permission: "exporter.read", Risk: plugin.RiskSafe,
			AuditEvent: "exporter.list", Redact: []string{"password"}, Handle: listing(mode),
		})
	}
	cursor := listing("cursor")
	routes = append(routes, plugin.Route{
		ID: "exporter.revoking", Method: plugin.MethodGet, Path: "/revoking", Permission: "exporter.read", Risk: plugin.RiskSafe,
		AuditEvent: "exporter.list", Handle: func(rc *plugin.RequestContext) (any, error) {
			if rc.Query().Get("cursor") != "" && onLaterPage != nil {
				onLaterPage()
			}
			return cursor(rc)
		},
	})
	return append(routes, plugin.Route{
		ID: "exporter.write", Method: plugin.MethodPost, Path: "/write", Permission: "exporter.write", Risk: plugin.RiskWrite,
		AuditEvent: "exporter.write", Handle: func(*plugin.RequestContext) (any, error) { return map[string]bool{"ok": true}, nil },
	})
}

func (exportPlugin) Connect(context.Context, plugin.ConnectConfig) (plugin.Session, error) {
	return fakeSess{}, nil
}

func newExportHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarness(t, func(d *server.Deps) { d.Plugins.MustRegister(exportPlugin{}) })
	_ = h.store.Connections.Create(context.Background(), &models.Connection{ID: "c-exp", Name: "exp", Protocol: "exporter", OwnerID: "op", Transport: "direct"})
	return h
}

type minted struct {
	ID     string `json:"id"`
	Ticket string `json:"ticket"`
}

func mintExport(t *testing.T, h *harness, user, body string) (apiResp, minted) {
	t.Helper()
	resp := h.do(t, http.MethodPost, "/api/connections/c-exp/exports", user, strings.NewReader(body))
	var m minted
	_ = json.Unmarshal(resp.Body, &m)
	return resp, m
}

func fetchExport(t *testing.T, h *harness, user, ticket string) apiResp {
	t.Helper()
	return h.do(t, http.MethodGet, "/api/connections/c-exp/exports?ticket="+url.QueryEscape(ticket), user, nil)
}

func TestExportStreamsEveryKindOfListWithItsColumnsMasked(t *testing.T) {
	h := newExportHarness(t)
	for _, mode := range []string{"cursor", "offset", "all"} {
		for _, format := range []string{"csv", "ndjson"} {
			t.Run(mode+"/"+format, func(t *testing.T) {
				resp, m := mintExport(t, h, "op", `{"routeId":"exporter.`+mode+`","format":"`+format+`","columns":["id","password"],"name":"rows"}`)
				if resp.Status != http.StatusCreated || m.Ticket == "" {
					t.Fatalf("mint: %d %s", resp.Status, resp.Body)
				}
				got := fetchExport(t, h, "op", m.Ticket)
				if got.Status != http.StatusOK {
					t.Fatalf("export: %d %s", got.Status, got.Body)
				}
				body := string(got.Body)
				if strings.Contains(body, "hunter") || strings.Contains(body, "ref") {
					t.Fatalf("a masked or envelope value was exported: %.200s", body)
				}
				lines := strings.Split(strings.TrimRight(body, "\r\n"), "\n")
				wantLines := exportRows
				if format == "csv" {
					wantLines++
				}
				if len(lines) != wantLines {
					t.Fatalf("%d lines, want %d", len(lines), wantLines)
				}
				last := strings.TrimRight(lines[len(lines)-1], "\r")
				want := map[string]string{
					"csv":    strconv.Itoa(exportRows-1) + "," + plugin.RedactedValue,
					"ndjson": `{"id":` + strconv.Itoa(exportRows-1) + `,"password":"` + plugin.RedactedValue + `"}`,
				}[format]
				if last != want {
					t.Fatalf("last line %q, want %q", last, want)
				}
				if cd := got.Header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "."+format) {
					t.Fatalf("disposition %q", cd)
				}
			})
		}
	}
}

// A link tried from another session is spent, so a leaked link gets one failed
// try and no second chance.
func TestAnExportLinkIsSpentOnceAndOnlyInItsOwnSession(t *testing.T) {
	h := newExportHarness(t)
	_, m := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`)

	other := h.sessionMgr.Create("op")
	req, _ := http.NewRequest(http.MethodGet, h.ts.URL+"/api/connections/c-exp/exports?ticket="+url.QueryEscape(m.Ticket), nil)
	req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: other.ID})
	resp, err := h.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("another session: %d", resp.StatusCode)
	}
	if got := fetchExport(t, h, "op", m.Ticket); got.Status != http.StatusUnauthorized {
		t.Fatalf("a link tried from another session must be spent: %d", got.Status)
	}

	_, m = mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`)
	if got := fetchExport(t, h, "op", m.Ticket); got.Status != http.StatusOK {
		t.Fatalf("own session: %d %s", got.Status, got.Body)
	}
	if got := fetchExport(t, h, "op", m.Ticket); got.Status != http.StatusUnauthorized {
		t.Fatalf("second use: %d", got.Status)
	}
}

func TestAccessLostBeforeTheDownloadRefusesIt(t *testing.T) {
	h := newExportHarness(t)
	ctx := context.Background()
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-exp", ConnectionID: "c-exp", SubjectID: "op2", Access: models.AccessView})
	resp, m := mintExport(t, h, "op2", `{"routeId":"exporter.cursor","format":"csv"}`)
	if resp.Status != http.StatusCreated {
		t.Fatalf("mint: %d %s", resp.Status, resp.Body)
	}
	_ = h.store.Grants.Delete(ctx, "g-exp")
	if got := fetchExport(t, h, "op2", m.Ticket); got.Status != http.StatusForbidden {
		t.Fatalf("revoked: %d %s", got.Status, got.Body)
	}
	st := h.do(t, http.MethodGet, "/api/connections/c-exp/exports/"+m.ID, "op2", nil)
	if !strings.Contains(string(st.Body), `"outcome":"failed"`) {
		t.Fatalf("status %s", st.Body)
	}
	rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "data.export"})
	if len(rows) != 1 || rows[0].Result != models.AuditDenied || rows[0].Params["outcome"] != "failed" {
		t.Fatalf("audit %+v", rows)
	}
}

func TestOnlyPlainReadsCanBeExported(t *testing.T) {
	h := newExportHarness(t)
	resp, _ := mintExport(t, h, "op", `{"routeId":"exporter.write","format":"csv"}`)
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("write route: %d %s", resp.Status, resp.Body)
	}
	resp, _ = mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"xlsx"}`)
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("unknown format: %d %s", resp.Status, resp.Body)
	}
}

func TestAUserRunsAtMostTwoExports(t *testing.T) {
	h := newExportHarness(t)
	for i := range 2 {
		if resp, _ := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`); resp.Status != http.StatusCreated {
			t.Fatalf("export %d: %d", i, resp.Status)
		}
	}
	resp, _ := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`)
	if resp.Status != http.StatusTooManyRequests || !strings.Contains(string(resp.Body), "exports running") {
		t.Fatalf("third: %d %s", resp.Status, resp.Body)
	}
	if resp, _ := mintExport(t, h, "op2", `{"routeId":"exporter.cursor","format":"csv"}`); resp.Status == http.StatusTooManyRequests {
		t.Fatal("another user is limited by op's exports")
	}
}

func TestEveryExportOutcomeIsAudited(t *testing.T) {
	h := newExportHarness(t)
	ctx := context.Background()
	_, m := mintExport(t, h, "op", `{"routeId":"exporter.offset","format":"ndjson","maxRows":1500}`)
	got := fetchExport(t, h, "op", m.Ticket)
	if got.Status != http.StatusOK || strings.Count(string(got.Body), "\n") != 1501 || !strings.HasSuffix(string(got.Body), `{"$export":{"truncated":true,"rows":1500}}`+"\n") {
		t.Fatalf("truncated export: %d, %d lines", got.Status, strings.Count(string(got.Body), "\n"))
	}
	st := h.do(t, http.MethodGet, "/api/connections/c-exp/exports/"+m.ID, "op", nil)
	if !strings.Contains(string(st.Body), `"outcome":"truncated"`) || !strings.Contains(string(st.Body), `"rows":1500`) {
		t.Fatalf("status %s", st.Body)
	}

	_, m = mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`)
	if got := h.do(t, http.MethodDelete, "/api/connections/c-exp/exports/"+m.ID, "op", nil); got.Status != http.StatusNoContent {
		t.Fatalf("cancel: %d", got.Status)
	}
	_, m = mintExport(t, h, "op", `{"routeId":"exporter.all","format":"csv"}`)
	fetchExport(t, h, "op", m.Ticket)

	rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "data.export"})
	outcomes := map[string]int{}
	for _, r := range rows {
		outcomes[r.Params["outcome"]]++
		if r.Params["format"] == "" || r.Params["route"] == "" {
			t.Fatalf("audit row lacks format or route: %+v", r.Params)
		}
	}
	if outcomes["truncated"] != 1 || outcomes["complete"] != 1 || outcomes["aborted"] != 1 {
		t.Fatalf("outcomes %v", outcomes)
	}
}

func TestAccessLostDuringAnExportAbortsIt(t *testing.T) {
	h := newExportHarness(t)
	server.RecheckExportsEveryPage(t)
	ctx := context.Background()
	_ = h.store.Grants.Create(ctx, &models.Grant{ID: "g-exp", ConnectionID: "c-exp", SubjectID: "op2", Access: models.AccessView})
	onLaterPage = func() { _ = h.store.Grants.Delete(ctx, "g-exp") }
	t.Cleanup(func() { onLaterPage = nil })

	_, m := mintExport(t, h, "op2", `{"routeId":"exporter.revoking","format":"ndjson"}`)
	got := fetchExport(t, h, "op2", m.Ticket)
	if n := strings.Count(string(got.Body), "\n"); n >= exportRows {
		t.Fatalf("the export ran to the end (%d rows) after access ended", n)
	}
	rows, _ := h.store.Audit.List(ctx, store.AuditFilter{Event: "data.export"})
	if len(rows) != 1 || rows[0].Result != models.AuditDenied || rows[0].Params["outcome"] != "failed" {
		t.Fatalf("audit %+v", rows)
	}
}

func TestTheExportLinkCarriesNoFilter(t *testing.T) {
	h := newExportHarness(t)
	_, m := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv","query":"filter=zq-needle"}`)
	raw, err := base64.RawURLEncoding.DecodeString(m.Ticket)
	if err != nil || len(raw) != 32 || strings.Contains(m.Ticket, ".") {
		t.Fatalf("the link must be an opaque random id: %q", m.Ticket)
	}
	if strings.Contains(string(raw), "zq-needle") || strings.Contains(string(raw), "filter") {
		t.Fatalf("the link carries the filter: %q", raw)
	}
}

func TestADownloadAfterACancelSaysSo(t *testing.T) {
	h := newExportHarness(t)
	_, m := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`)
	if got := h.do(t, http.MethodDelete, "/api/connections/c-exp/exports/"+m.ID, "op", nil); got.Status != http.StatusNoContent {
		t.Fatalf("cancel: %d", got.Status)
	}
	got := fetchExport(t, h, "op", m.Ticket)
	if got.Status != http.StatusConflict || !strings.Contains(string(got.Body), "cancelled") {
		t.Fatalf("after cancel: %d %s", got.Status, got.Body)
	}
	for range 2 {
		if resp, _ := mintExport(t, h, "op", `{"routeId":"exporter.cursor","format":"csv"}`); resp.Status != http.StatusCreated {
			t.Fatalf("a cancelled export still holds a slot: %d", resp.Status)
		}
	}
}
