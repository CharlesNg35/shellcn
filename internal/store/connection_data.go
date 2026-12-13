package store

import (
	"context"
	"errors"
	"fmt"
)

// DeleteConnectionData removes the rows a deleted connection leaves in other
// tables: its grants and placements, plugin storage, AI chats, and query
// history and saved queries (chats and queries can quote secrets). Audit
// entries, recordings and agent enrollments are records of what happened and
// stay. It keeps going past a failure and reports every one.
func (s *Store) DeleteConnectionData(ctx context.Context, connectionID string) error {
	var errs []error
	note := func(what string, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", what, err))
		}
	}
	if grants, err := s.Grants.ListByConnection(ctx, connectionID); err != nil {
		note("list grants", err)
	} else {
		for _, g := range grants {
			note("delete grant "+g.ID, s.Grants.Delete(ctx, g.ID))
		}
	}
	note("delete placements", s.ConnectionPlacements.DeleteByConnection(ctx, connectionID))
	note("delete plugin storage", s.PluginStorage.DeleteByConnection(ctx, connectionID))
	if convs, err := s.AIConversations.ListByConnection(ctx, connectionID); err != nil {
		note("list AI conversations", err)
	} else {
		for _, c := range convs {
			if err := s.AIMessages.DeleteByConversation(ctx, c.ID); err != nil {
				note("delete AI messages of "+c.ID, err)
				continue
			}
			note("delete AI conversation "+c.ID, s.AIConversations.Delete(ctx, c.ID))
		}
	}
	note("delete query history", s.QueryHistory.DeleteByConnection(ctx, connectionID))
	note("delete saved queries", s.SavedQueries.DeleteByConnection(ctx, connectionID))
	return errors.Join(errs...)
}
