package server

import "context"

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

// MaxAuthCookies is the per-request session and proxy cookie limit.
const MaxAuthCookies = maxAuthCookies
