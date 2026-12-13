package server_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// saveConn PUTs a connection save made from its current stored version, the
// way the form sends it, unless the body names a version itself.
func (h *harness) saveConn(t *testing.T, path, userID, body string) apiResp {
	t.Helper()
	if !strings.Contains(body, `"version"`) && strings.HasPrefix(body, "{") {
		conn, err := h.store.Connections.Get(context.Background(), strings.TrimPrefix(path, "/api/connections/"))
		if err == nil {
			sep := ","
			if strings.TrimSpace(body[1:]) == "}" {
				sep = ""
			}
			body = fmt.Sprintf(`{"version":%d%s%s`, conn.Version, sep, body[1:])
		}
	}
	return h.do(t, http.MethodPut, path, userID, strings.NewReader(body))
}

func (h *harness) conditionalGet(t *testing.T, path, userID, etag string) apiResp {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.ts.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	return h.doReq(t, req, userID)
}

func TestCatalogRevalidatesWithAnETag(t *testing.T) {
	h := newHarness(t)
	for _, path := range []string{"/api/connections", "/api/connection-folders"} {
		first := h.conditionalGet(t, path, "op", "")
		etag := first.Header.Get("ETag")
		if first.Status != http.StatusOK || etag == "" {
			t.Fatalf("%s: status %d, ETag %q", path, first.Status, etag)
		}
		if cc := first.Header.Get("Cache-Control"); !strings.Contains(cc, "no-cache") {
			t.Errorf("%s: Cache-Control %q should force revalidation", path, cc)
		}
		again := h.conditionalGet(t, path, "op", etag)
		if again.Status != http.StatusNotModified || len(again.Body) != 0 {
			t.Fatalf("%s: unchanged catalog = %d %q, want an empty 304", path, again.Status, again.Body)
		}
		if other := h.conditionalGet(t, path, "op2", etag); other.Status != http.StatusOK {
			t.Errorf("%s: another user's ETag must not match: got %d", path, other.Status)
		}
	}
}

func TestCatalogETagMovesWithEachChange(t *testing.T) {
	h := newHarness(t)
	etag := func(user string) string {
		t.Helper()
		return h.conditionalGet(t, "/api/connections", user, "").Header.Get("ETag")
	}
	expectChange := func(name, user string, mutate func()) {
		t.Helper()
		before := etag(user)
		mutate()
		if after := h.conditionalGet(t, "/api/connections", user, before); after.Status != http.StatusOK {
			t.Errorf("%s: %s still revalidates as unchanged", name, user)
		}
	}
	ok := func(resp apiResp, want int) {
		t.Helper()
		if resp.Status != want {
			t.Fatalf("want %d, got %d (%s)", want, resp.Status, resp.Body)
		}
	}

	var grantID string
	expectChange("rename", "op", func() {
		ok(h.saveConn(t, "/api/connections/c-op", "op", `{"name":"renamed","config":{"host":"h"}}`), http.StatusOK)
	})
	expectChange("share", "viewer", func() {
		resp := h.do(t, http.MethodPost, "/api/connections/c-op/grants", "op", strings.NewReader(`{"subjectId":"viewer","access":"view"}`))
		ok(resp, http.StatusCreated)
		grantID = createConnID(t, resp)
	})
	expectChange("revoke", "viewer", func() {
		ok(h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+grantID, "op", nil), http.StatusOK)
	})
	expectChange("create", "op", func() {
		ok(h.do(t, http.MethodPost, "/api/connections", "op", strings.NewReader(`{"name":"new","protocol":"tester","transport":"direct","config":{"host":"h"}}`)), http.StatusCreated)
	})
	expectChange("delete", "op", func() {
		ok(h.do(t, http.MethodDelete, "/api/connections/c-boom", "op", nil), http.StatusOK)
	})

	before := etag("op")
	ok(h.do(t, http.MethodPost, "/api/connection-folders", "op2", strings.NewReader(`{"name":"Mine"}`)), http.StatusCreated)
	if after := h.conditionalGet(t, "/api/connections", "op", before); after.Status != http.StatusNotModified {
		t.Errorf("another user's folder changed op's catalog: got %d", after.Status)
	}
	expectChange("own folder", "op2", func() {
		ok(h.do(t, http.MethodPost, "/api/connection-folders", "op2", strings.NewReader(`{"name":"Second"}`)), http.StatusCreated)
	})
}

func TestConnectionRoutesMarkAConnectionThatIsGone(t *testing.T) {
	h := newHarness(t)
	gone := func(resp apiResp) bool { return resp.Header.Get("X-ShellCN-Connection") == "gone" }

	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/no.such.route", "op", nil); resp.Status != http.StatusNotFound || gone(resp) {
		t.Errorf("a missing route on a live connection = %d gone=%v, want a plain 404", resp.Status, gone(resp))
	}

	resp := h.do(t, http.MethodPost, "/api/connections/c-op/grants", "op", strings.NewReader(`{"subjectId":"viewer","access":"view"}`))
	grantID := createConnID(t, resp)
	if resp := h.do(t, http.MethodPost, "/api/connections/c-op/x/tester.input", "viewer", strings.NewReader(`{"name":"x"}`)); resp.Status != http.StatusForbidden || gone(resp) {
		t.Errorf("an action beyond a view grant = %d gone=%v, want a plain 403", resp.Status, gone(resp))
	}
	h.do(t, http.MethodDelete, "/api/connections/c-op/grants/"+grantID, "op", nil)
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/x/tester.list", "viewer", nil); resp.Status != http.StatusForbidden || !gone(resp) {
		t.Errorf("after the grant is revoked = %d gone=%v, want 403 marked gone", resp.Status, gone(resp))
	}

	h.do(t, http.MethodDelete, "/api/connections/c-boom", "op", nil)
	for _, path := range []string{"/api/connections/c-boom/x/boom.list", "/api/connections/c-boom/session"} {
		if resp := h.do(t, http.MethodGet, path, "op", nil); resp.Status != http.StatusNotFound || !gone(resp) {
			t.Errorf("%s after delete = %d gone=%v, want 404 marked gone", path, resp.Status, gone(resp))
		}
	}
}
