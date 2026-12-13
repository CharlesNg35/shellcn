package server

import "context"

// RecentAuditLines exposes the AI prompt's recent-operations lines to tests.
func (s *Server) RecentAuditLines(ctx context.Context, userID, connID string) []string {
	return s.recentAuditLines(ctx, userID, connID)
}
