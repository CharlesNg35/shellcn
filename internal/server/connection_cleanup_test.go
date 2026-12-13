package server_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
)

// Deleting a connection through the API leaves nothing of it in any store a
// user's data can sit in, while the same rows on another connection survive.
func TestDeletingAConnectionRemovesItsData(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if resp := record(t, h, "op", service.RecordInput{Query: "SELECT 'secret'"}); resp.Status != http.StatusCreated {
		t.Fatalf("record: %d %s", resp.Status, resp.Body)
	}
	saved := service.SavedQueryInput{Name: "kept", Query: "SELECT 2"}
	if resp := h.do(t, http.MethodPost, "/api/connections/c-op/saved-queries", "op", jsonBody(t, saved)); resp.Status != http.StatusCreated {
		t.Fatalf("save: %d %s", resp.Status, resp.Body)
	}
	for _, conn := range []string{"c-op", "c-boom"} {
		if err := h.store.Grants.Create(ctx, &models.Grant{ID: "g-" + conn, ConnectionID: conn, SubjectID: "op2", Access: models.AccessView}); err != nil {
			t.Fatal(err)
		}
		if err := h.store.ConnectionPlacements.Set(ctx, &models.ConnectionPlacement{UserID: "op", ConnectionID: conn}); err != nil {
			t.Fatal(err)
		}
		if err := h.store.PluginStorage.Put(ctx, &models.PluginStorageItem{Collection: "notes", Plugin: "tester", ConnectionID: conn, OwnerID: "op", ItemKey: "k", Value: []byte("token=abc")}); err != nil {
			t.Fatal(err)
		}
		if err := h.store.AIConversations.Create(ctx, &models.AIConversation{ID: "chat-" + conn, OwnerID: "op", ConnectionID: conn}); err != nil {
			t.Fatal(err)
		}
		if err := h.store.AIMessages.Append(ctx, &models.AIMessage{ID: "msg-" + conn, ConversationID: "chat-" + conn, Seq: -1, Role: "user", Content: "the root password is hunter2"}); err != nil {
			t.Fatal(err)
		}
	}

	if resp := h.do(t, http.MethodDelete, "/api/connections/c-op", "op", nil); resp.Status != http.StatusOK {
		t.Fatalf("delete connection: %d %s", resp.Status, resp.Body)
	}

	if left, err := h.store.QueryHistory.Page(ctx, "op", "c-op", store.HistoryQuery{}); err != nil || len(left) != 0 {
		t.Fatalf("history left: %+v, %v", left, err)
	}
	if left, err := h.store.SavedQueries.List(ctx, "op", "c-op"); err != nil || len(left) != 0 {
		t.Fatalf("saved queries left: %+v, %v", left, err)
	}
	if left, err := h.store.Grants.ListByConnection(ctx, "c-op"); err != nil || len(left) != 0 {
		t.Fatalf("grants left: %+v, %v", left, err)
	}
	placements, err := h.store.ConnectionPlacements.ListByUser(ctx, "op")
	if err != nil || len(placements) != 1 || placements[0].ConnectionID != "c-boom" {
		t.Fatalf("placements after delete: %+v, %v", placements, err)
	}
	if left, err := h.store.PluginStorage.List(ctx, store.PluginStorageFilter{Collection: "notes", Plugin: "tester", OwnerID: "op"}); err != nil || len(left) != 1 || left[0].ConnectionID != "c-boom" {
		t.Fatalf("plugin storage after delete: %+v, %v", left, err)
	}
	if left, err := h.store.AIConversations.List(ctx, "op", ""); err != nil || len(left) != 1 || left[0].ConnectionID != "c-boom" {
		t.Fatalf("AI conversations after delete: %+v, %v", left, err)
	}
	if left, err := h.store.AIMessages.List(ctx, "chat-c-op"); err != nil || len(left) != 0 {
		t.Fatalf("AI messages left: %+v, %v", left, err)
	}
	if kept, err := h.store.AIMessages.List(ctx, "chat-c-boom"); err != nil || len(kept) != 1 {
		t.Fatalf("another connection's AI messages: %+v, %v", kept, err)
	}
	if kept, err := h.store.Grants.ListByConnection(ctx, "c-boom"); err != nil || len(kept) != 1 {
		t.Fatalf("another connection's grants: %+v, %v", kept, err)
	}
}
