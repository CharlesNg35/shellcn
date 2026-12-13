package plugin

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestAuditDetailCleansKeysAndValues(t *testing.T) {
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	rc.AuditDetail("paths", "/a\r\nresult=allowed\u200e")
	rc.AuditDetail("no spaces", "x")
	rc.AuditDetail("", "x")
	rc.AuditDetail("long", strings.Repeat("é", AuditDetailMaxValue+1))
	got := rc.AuditDetails()
	if got["paths"] != "/aresult=allowed" {
		t.Fatalf("paths = %q", got["paths"])
	}
	if len(got) != 2 {
		t.Fatalf("kept %v, want only the valid keys", got)
	}
	if !strings.HasSuffix(got["long"], "…") || len([]rune(got["long"])) != AuditDetailMaxValue+1 {
		t.Fatalf("long value was not cut at the cap")
	}
}

func TestAuditDetailKeepsAtMostTheKeyCapButUpdatesKnownKeys(t *testing.T) {
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil)
	for i := range AuditDetailMaxKeys + 3 {
		rc.AuditDetail(fmt.Sprintf("k%02d", i), "x")
	}
	rc.AuditDetail("k00", "updated")
	if n := len(rc.AuditDetails()); n != AuditDetailMaxKeys {
		t.Fatalf("kept %d keys", n)
	}
	if rc.AuditDetails()["k00"] != "updated" {
		t.Fatal("a known key was not updated at the cap")
	}
}
