package store

import (
	"context"
	"errors"
	"fmt"
)

// DeleteConnectionData removes the rows a deleted connection leaves in other
// tables: its grants and placements, plugin storage, AI chats, query history
// and saved queries (chats and queries can quote secrets), preferences and
// unredeemed download tickets. Audit
// entries, recordings and agent enrollments are records of what happened and
// stay. It keeps going past a failure and reports every one.
func (s *Store) DeleteConnectionData(ctx context.Context, connectionID string) error {
	var errs []error
	note := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	note("delete grants", s.Grants.DeleteByConnection(ctx, connectionID))
	note("delete placements", s.ConnectionPlacements.DeleteByConnection(ctx, connectionID))
	note("delete plugin storage", s.PluginStorage.DeleteByConnection(ctx, connectionID))
	note("delete AI conversations", s.AIConversations.DeleteByConnection(ctx, connectionID))
	note("delete query history", s.QueryHistory.DeleteByConnection(ctx, connectionID))
	note("delete saved queries", s.SavedQueries.DeleteByConnection(ctx, connectionID))
	note("delete preferences", s.Preferences.DeleteByConnection(ctx, connectionID))
	note("delete download tickets", s.DownloadTickets.DeleteByConnection(ctx, connectionID))
	return errors.Join(errs...)
}
