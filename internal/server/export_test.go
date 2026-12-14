package server

import (
	"context"
	"testing"
)

// RecentAuditLines exposes the AI prompt's recent-operations lines to tests.
func (s *Server) RecentAuditLines(ctx context.Context, userID, connID string) []string {
	return s.recentAuditLines(ctx, userID, connID)
}

// RecheckExportsEveryPage makes a running export re-check its access before
// every page, for the length of the test.
func RecheckExportsEveryPage(t interface{ Cleanup(func()) }) {
	old := exportRecheckPages
	exportRecheckPages = 1
	t.Cleanup(func() { exportRecheckPages = old })
}

// SetAuditExportMaxRowsForTest lowers the audit export's row cap for one test.
func SetAuditExportMaxRowsForTest(t *testing.T, n int) {
	old := auditExportMaxRows
	auditExportMaxRows = n
	t.Cleanup(func() { auditExportMaxRows = old })
}
