package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/charlesng35/shellcn/internal/secrets"
	"github.com/charlesng35/shellcn/internal/service"
	"github.com/charlesng35/shellcn/internal/store"
)

// A search walks the history batch by batch, so its pages still line up when
// the matches are spread over many batches.
func TestHistorySearchPagesAcrossBatches(t *testing.T) {
	ctx := context.Background()
	key, _ := secrets.GenerateMasterKey()
	vault, err := secrets.NewVault(key)
	if err != nil {
		t.Fatal(err)
	}
	st := store.NewMemory()
	svc := service.NewQueryHistoryService(st.QueryHistory, st.SavedQueries, vault)
	for i := range 150 {
		text := fmt.Sprintf("SELECT %d", i)
		if i%3 == 0 {
			text = fmt.Sprintf("SELECT 'needle' AS n%d", i)
		}
		if _, err := svc.Record(ctx, "u1", "c1", service.RecordInput{Query: text}); err != nil {
			t.Fatal(err)
		}
	}

	seen := 0
	filter := service.HistoryFilter{Search: "NEEDLE", Limit: 7}
	for pages := 0; ; pages++ {
		page, err := svc.List(ctx, "u1", "c1", filter)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(page.Items)
		if !page.HasMore {
			break
		}
		if pages > 20 {
			t.Fatal("paging does not end")
		}
		filter.Before = page.Items[len(page.Items)-1].ID
	}
	if seen != 50 {
		t.Fatalf("search found %d matches, want 50", seen)
	}

	first, err := svc.List(ctx, "u1", "c1", service.HistoryFilter{Limit: 2})
	if err != nil || len(first.Items) != 2 || !first.HasMore || first.Items[0].Query != "SELECT 149" {
		t.Fatalf("first page = %+v, %v", first, err)
	}
	gone, err := svc.List(ctx, "u1", "c1", service.HistoryFilter{Before: "missing"})
	if err != nil || len(gone.Items) != 0 {
		t.Fatalf("page after a deleted entry = %+v, %v", gone, err)
	}
}
