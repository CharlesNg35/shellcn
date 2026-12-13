package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
)

func TestDeletingAConnectionRemovesItsQueries(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if resp := record(t, h, "op", service.RecordInput{Query: "SELECT 'secret'"}); resp.Status != http.StatusCreated {
		t.Fatalf("record: %d %s", resp.Status, resp.Body)
	}
	saved := service.SavedQueryInput{Name: "kept", Query: "SELECT 2"}
	if resp := h.do(t, http.MethodPost, "/api/connections/c-op/saved-queries", "op", jsonBody(t, saved)); resp.Status != http.StatusCreated {
		t.Fatalf("save: %d %s", resp.Status, resp.Body)
	}
	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op", "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("delete connection: %d %s", resp.Status, resp.Body)
	}
	if left, err := h.store.QueryHistory.Page(ctx, "op", "c-op", store.HistoryQuery{}); err != nil || len(left) != 0 {
		t.Fatalf("history left after deleting the connection: %+v, %v", left, err)
	}
	if left, err := h.store.SavedQueries.List(ctx, "op", "c-op"); err != nil || len(left) != 0 {
		t.Fatalf("saved queries left after deleting the connection: %+v, %v", left, err)
	}
}
