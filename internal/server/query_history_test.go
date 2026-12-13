package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
)

func jsonBody(t *testing.T, v any) *bytes.Reader {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(b)
}

type historyPage struct {
	Items   []models.QueryHistoryItem `json:"items"`
	HasMore bool                      `json:"hasMore"`
}

func listHistory(t *testing.T, h *harness, user, query string) historyPage {
	t.Helper()
	resp := h.do(t, http.MethodGet, "/api/connections/c-op/query-history"+query, user, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("list history: %d %s", resp.Status, resp.Body)
	}
	var page historyPage
	if err := json.Unmarshal(resp.Body, &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func record(t *testing.T, h *harness, user string, in service.RecordInput) apiResp {
	t.Helper()
	return h.do(t, http.MethodPost, "/api/connections/c-op/query-history", user, jsonBody(t, in))
}

func TestQueryHistoryRecordListSearchAndDedupe(t *testing.T) {
	h := newHarness(t)
	secret := "SELECT * FROM users WHERE token = 'hunter2-secret'"
	for _, in := range []service.RecordInput{
		{Scope: "db:app", Query: "SELECT 1", Status: models.QueryStatusOK, ElapsedMS: 3, RowCount: 1, Statements: 1},
		{Scope: "db:app", Query: secret, Status: models.QueryStatusError},
		{Scope: "db:other", Query: "select now()"},
	} {
		if resp := record(t, h, "op", in); resp.Status != http.StatusCreated {
			t.Fatalf("record: %d %s", resp.Status, resp.Body)
		}
	}
	if resp := record(t, h, "op", service.RecordInput{Scope: "db:other", Query: "select now()", Status: models.QueryStatusCancelled}); resp.Status != http.StatusCreated {
		t.Fatalf("record duplicate: %d %s", resp.Status, resp.Body)
	}

	page := listHistory(t, h, "op", "")
	if len(page.Items) != 3 {
		t.Fatalf("want 3 entries after the duplicate run, got %+v", page.Items)
	}
	if page.Items[0].Query != "select now()" || page.Items[0].Status != models.QueryStatusCancelled {
		t.Fatalf("newest entry = %+v", page.Items[0])
	}
	if got := listHistory(t, h, "op", "?q=HUNTER2"); len(got.Items) != 1 || got.Items[0].Query != secret {
		t.Fatalf("search = %+v", got.Items)
	}
	if got := listHistory(t, h, "op", "?scope=db:app"); len(got.Items) != 2 {
		t.Fatalf("scope filter = %+v", got.Items)
	}
	first := listHistory(t, h, "op", "?limit=2")
	if len(first.Items) != 2 || !first.HasMore {
		t.Fatalf("first page = %+v", first)
	}
	rest := listHistory(t, h, "op", "?limit=2&before="+first.Items[1].ID)
	if len(rest.Items) != 1 || rest.HasMore || rest.Items[0].Query != "SELECT 1" {
		t.Fatalf("second page = %+v", rest)
	}

	stored, err := h.store.QueryHistory.Page(context.Background(), "op", "c-op", store.HistoryQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range stored {
		if bytes.Contains(e.QueryCiphertext, []byte("hunter2")) || bytes.Contains(e.QueryCiphertext, []byte("SELECT")) {
			t.Fatalf("query stored in plaintext: %q", e.QueryCiphertext)
		}
	}
}

func TestQueryHistoryIsPrivatePerUser(t *testing.T) {
	h := newHarness(t)
	if err := h.store.Grants.Create(context.Background(), &models.Grant{ID: "g-op2", ConnectionID: "c-op", SubjectID: "op2", Access: models.AccessView}); err != nil {
		t.Fatal(err)
	}
	resp := record(t, h, "op", service.RecordInput{Query: "SELECT 'mine'"})
	var mine models.QueryHistoryItem
	_ = json.Unmarshal(resp.Body, &mine)

	if got := listHistory(t, h, "op2", ""); len(got.Items) != 0 {
		t.Fatalf("op2 sees op's history: %+v", got.Items)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op/query-history/"+mine.ID, "op2", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("op2 deleting op's entry: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op/query-history", "op2", nil); resp.Status != http.StatusNoContent {
		t.Fatalf("op2 clear: %d", resp.Status)
	}
	if got := listHistory(t, h, "op", ""); len(got.Items) != 1 {
		t.Fatalf("op2's clear removed op's history: %+v", got.Items)
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/query-history", "viewer", nil); resp.Status != http.StatusForbidden {
		t.Fatalf("user without access: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodGet, "/api/connections/c-op/query-history", "", nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op/query-history/"+mine.ID, "op", nil); resp.Status != http.StatusNoContent {
		t.Fatalf("owner delete: %d", resp.Status)
	}
}

func TestQueryHistoryCapAndSizeLimit(t *testing.T) {
	h := newHarness(t)
	for i := range service.MaxQueryHistoryEntries + 5 {
		if resp := record(t, h, "op", service.RecordInput{Query: fmt.Sprintf("SELECT %d", i)}); resp.Status != http.StatusCreated {
			t.Fatalf("record %d: %d %s", i, resp.Status, resp.Body)
		}
	}
	stored, _ := h.store.QueryHistory.Page(context.Background(), "op", "c-op", store.HistoryQuery{})
	if len(stored) != service.MaxQueryHistoryEntries {
		t.Fatalf("kept %d entries, want %d", len(stored), service.MaxQueryHistoryEntries)
	}
	page := listHistory(t, h, "op", "?limit=500")
	if len(page.Items) != service.MaxHistoryPage || page.Items[0].Query != fmt.Sprintf("SELECT %d", service.MaxQueryHistoryEntries+4) {
		t.Fatalf("page = %d items, newest %+v", len(page.Items), page.Items[0])
	}
	if got := listHistory(t, h, "op", "?q=SELECT%200"); len(got.Items) != 0 {
		t.Fatalf("pruned entry still listed: %+v", got.Items)
	}

	huge := strings.Repeat("x", service.MaxQueryBytes+1)
	if resp := record(t, h, "op", service.RecordInput{Query: huge}); resp.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized query: %d", resp.Status)
	}
	if resp := record(t, h, "op", service.RecordInput{Query: "  "}); resp.Status != http.StatusBadRequest {
		t.Fatalf("blank query: %d", resp.Status)
	}
	if resp := record(t, h, "op", service.RecordInput{Query: "SELECT 1", Status: "bogus"}); resp.Status != http.StatusBadRequest {
		t.Fatalf("bad status: %d", resp.Status)
	}
}

func TestSavedQueriesCRUD(t *testing.T) {
	h := newHarness(t)
	create := func(user string, in service.SavedQueryInput) apiResp {
		return h.do(t, http.MethodPost, "/api/connections/c-op/saved-queries", user, jsonBody(t, in))
	}
	resp := create("op", service.SavedQueryInput{Name: "Active users", Query: "SELECT * FROM users WHERE active", Scope: "db:app"})
	if resp.Status != http.StatusCreated {
		t.Fatalf("create: %d %s", resp.Status, resp.Body)
	}
	var saved models.SavedQueryItem
	_ = json.Unmarshal(resp.Body, &saved)
	if resp := create("op", service.SavedQueryInput{Name: "active USERS", Query: "SELECT 2"}); resp.Status != http.StatusConflict {
		t.Fatalf("duplicate name: %d", resp.Status)
	}
	if resp := create("op", service.SavedQueryInput{Name: " ", Query: "SELECT 2"}); resp.Status != http.StatusBadRequest || !strings.Contains(string(resp.Body), `"field":"name"`) {
		t.Fatalf("blank name: %d %s", resp.Status, resp.Body)
	}
	if resp := create("op", service.SavedQueryInput{Name: "Counts", Query: "SELECT count(*) FROM orders"}); resp.Status != http.StatusCreated {
		t.Fatalf("second create: %d", resp.Status)
	}

	var list []models.SavedQueryItem
	resp = h.do(t, http.MethodGet, "/api/connections/c-op/saved-queries?q=orders", "op", nil)
	_ = json.Unmarshal(resp.Body, &list)
	if len(list) != 1 || list[0].Name != "Counts" {
		t.Fatalf("search = %+v", list)
	}

	resp = h.do(t, http.MethodPut, "/api/connections/c-op/saved-queries/"+saved.ID, "op",
		jsonBody(t, service.SavedQueryInput{Name: "Counts", Query: "SELECT 3"}))
	if resp.Status != http.StatusConflict {
		t.Fatalf("rename onto an existing name: %d", resp.Status)
	}
	resp = h.do(t, http.MethodPut, "/api/connections/c-op/saved-queries/"+saved.ID, "op",
		jsonBody(t, service.SavedQueryInput{Name: "All users", Query: "SELECT * FROM users"}))
	if resp.Status != http.StatusOK {
		t.Fatalf("update: %d %s", resp.Status, resp.Body)
	}

	if err := h.store.Grants.Create(context.Background(), &models.Grant{ID: "g-op2", ConnectionID: "c-op", SubjectID: "op2", Access: models.AccessView}); err != nil {
		t.Fatal(err)
	}
	resp = h.do(t, http.MethodGet, "/api/connections/c-op/saved-queries", "op2", nil)
	_ = json.Unmarshal(resp.Body, &list)
	if len(list) != 0 {
		t.Fatalf("op2 sees op's saved queries: %+v", list)
	}
	if resp := h.do(t, http.MethodPut, "/api/connections/c-op/saved-queries/"+saved.ID, "op2",
		jsonBody(t, service.SavedQueryInput{Name: "x", Query: "SELECT 1"})); resp.Status != http.StatusNotFound {
		t.Fatalf("op2 update: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op/saved-queries/"+saved.ID, "op2", nil); resp.Status != http.StatusNotFound {
		t.Fatalf("op2 delete: %d", resp.Status)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op/saved-queries/"+saved.ID, "op", nil); resp.Status != http.StatusNoContent {
		t.Fatalf("delete: %d", resp.Status)
	}

	stored, _ := h.store.SavedQueries.List(context.Background(), "op", "c-op")
	for _, q := range stored {
		if bytes.Contains(q.QueryCiphertext, []byte("orders")) {
			t.Fatalf("saved query stored in plaintext")
		}
	}
}
