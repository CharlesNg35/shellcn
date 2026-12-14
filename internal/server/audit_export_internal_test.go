package server

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/internal/store"
)

// A row stamped inside the export's window but committed after its first page
// was read must not repeat a row on a later page, and no row is lost.
func TestAnAuditExportPagerRepeatsNoRowWhenOneCommitsLate(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	until := time.Now()
	const n = 300
	for i := range n {
		if err := st.Audit.Append(ctx, &models.AuditEntry{
			ID: fmt.Sprintf("r%04d", i), Time: until.Add(-time.Duration(n-i) * time.Second), UserID: "u", Event: "e", Result: models.AuditAllowed,
		}); err != nil {
			t.Fatal(err)
		}
	}
	pager := auditExportPager(st.Audit, store.AuditFilter{UserID: "u", Until: until}, false)
	seen := map[string]int{}
	cursor := ""
	for page := 0; ; page++ {
		if page > n {
			t.Fatal("the pages never end")
		}
		rows, next, err := pager(ctx, cursor, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range rows {
			seen[fmt.Sprint(r["time"])]++
		}
		if page < 3 {
			if err := st.Audit.Append(ctx, &models.AuditEntry{
				ID: fmt.Sprintf("late%d", page), Time: until.Add(-time.Duration(5+page) * time.Millisecond), UserID: "u", Event: "e", Result: models.AuditAllowed,
			}); err != nil {
				t.Fatal(err)
			}
		}
		if next == "" {
			break
		}
		cursor = next
	}
	for at, times := range seen {
		if times > 1 {
			t.Fatalf("row at %s exported %d times", at, times)
		}
	}
	if len(seen) < n {
		t.Fatalf("exported %d distinct rows, want at least %d", len(seen), n)
	}
}

func TestAnAuditExportPagerRefusesABadCursor(t *testing.T) {
	pager := auditExportPager(store.NewMemory().Audit, store.AuditFilter{}, false)
	if _, _, err := pager(context.Background(), "not-a-cursor", 10); err == nil {
		t.Fatal("a bad cursor was accepted")
	}
}
