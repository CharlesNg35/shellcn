package server

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	summaries := s.deps.Plugins.Summaries()
	if s.deps.Protocols != nil {
		ctx := r.Context()
		user, _ := userFrom(ctx)
		states, err := s.deps.Protocols.States(ctx)
		if err != nil {
			writeError(w, s.deps.Logger, err)
			return
		}
		isAdmin := user.HasRole(models.RoleAdmin)
		visible := make([]plugin.Summary, 0, len(summaries))
		for _, su := range summaries {
			if states[su.Name].Allows(isAdmin) {
				visible = append(visible, su)
			}
		}
		summaries = visible
	}
	writeJSON(w, http.StatusOK, summaries)
}

func (s *Server) handleListCredentialKinds(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Plugins.CredentialKinds())
}

func (s *Server) handleGetPlugin(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	proj, ok := s.deps.Plugins.Projection(name)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

type connectionDTO struct {
	ID        string         `json:"id"`
	Name      string         `json:"name"`
	Protocol  string         `json:"protocol"`
	Icon      *plugin.Icon   `json:"icon,omitempty"`
	Transport string         `json:"transport"`
	Config    map[string]any `json:"config,omitempty"`
	Online    bool           `json:"online"`
	Status    string         `json:"status,omitempty"`
	CanManage bool           `json:"canManage"`
	CanShare  bool           `json:"canShare"`
	// CanAdminSettings: an administrator may change this connection's
	// admin-only settings though they do not own it.
	CanAdminSettings   bool               `json:"canAdminSettings,omitempty"`
	Access             string             `json:"access"`
	Owned              bool               `json:"owned"`
	OwnerName          string             `json:"ownerName,omitempty"`
	SharedWithMe       bool               `json:"sharedWithMe"`
	SharedByMe         bool               `json:"sharedByMe"`
	Recording          map[string]string  `json:"recording,omitempty"`
	AIMode             models.AIMode      `json:"aiMode,omitempty"`
	AIAllowDestructive bool               `json:"aiAllowDestructive,omitempty"`
	AIAutoApprove      bool               `json:"aiAutoApprove,omitempty"`
	FolderID           string             `json:"folderId,omitempty"`
	SortOrder          int                `json:"sortOrder"`
	Favorite           bool               `json:"favorite"`
	Health             string             `json:"health,omitempty"`
	HealthCause        string             `json:"healthCause,omitempty"`
	HealthAt           *time.Time         `json:"healthAt,omitempty"`
	Environment        models.Environment `json:"environment,omitempty"`
}

func (s *Server) handleListConnections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	if s.catalogNotModified(w, r, user) {
		return
	}

	access, err := s.loadConnectionAccess(ctx, user)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	placements, err := s.deps.Store.ConnectionPlacements.ListByUser(ctx, user.ID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	placementByConnection := make(map[string]models.ConnectionPlacement, len(placements))
	for _, p := range placements {
		placementByConnection[p.ConnectionID] = p
	}
	out := make([]connectionDTO, 0, len(access.conns))
	names := map[string]string{}
	for _, c := range access.conns {
		dto := s.toConnectionDTO(c)
		s.applyConnectionAccess(ctx, user, c, &dto, access, names)
		if p, ok := placementByConnection[c.ID]; ok {
			dto.FolderID = p.FolderID
			dto.SortOrder = p.SortOrder
			dto.Favorite = p.Favorite
			dto.Health, dto.HealthCause, dto.HealthAt = p.Health, p.HealthCause, p.HealthAt
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, out)
}

// connectionAccess is everything needed to describe a user's access to their
// connections, loaded with a fixed number of queries however many there are.
type connectionAccess struct {
	conns      []models.Connection
	grantsToMe map[string]models.Grant
	sharedByMe map[string]bool
}

func (s *Server) loadConnectionAccess(ctx context.Context, user models.User) (connectionAccess, error) {
	owned, err := s.deps.Store.Connections.ListByOwner(ctx, user.ID)
	if err != nil {
		return connectionAccess{}, err
	}
	grants, err := s.deps.Store.Grants.ListBySubject(ctx, user.ID)
	if err != nil {
		return connectionAccess{}, err
	}
	access := connectionAccess{
		conns:      make([]models.Connection, 0, len(owned)+len(grants)),
		grantsToMe: make(map[string]models.Grant, len(grants)),
		sharedByMe: map[string]bool{},
	}
	seen := make(map[string]bool, len(owned))
	ownedIDs := make([]string, 0, len(owned))
	for _, c := range owned {
		seen[c.ID] = true
		ownedIDs = append(ownedIDs, c.ID)
		access.conns = append(access.conns, c)
	}
	var grantedIDs []string
	for _, g := range grants {
		access.grantsToMe[g.ConnectionID] = g
		if !seen[g.ConnectionID] {
			seen[g.ConnectionID] = true
			grantedIDs = append(grantedIDs, g.ConnectionID)
		}
	}
	if len(grantedIDs) > 0 {
		shared, err := s.deps.Store.Connections.GetMany(ctx, grantedIDs)
		if err != nil {
			return connectionAccess{}, err
		}
		access.conns = append(access.conns, shared...)
	}
	if len(ownedIDs) > 0 {
		outgoing, err := s.deps.Store.Grants.ListByConnections(ctx, ownedIDs)
		if err != nil {
			return connectionAccess{}, err
		}
		for _, g := range outgoing {
			access.sharedByMe[g.ConnectionID] = true
		}
	}
	sort.Slice(access.conns, func(i, j int) bool { return access.conns[i].Name < access.conns[j].Name })
	return access, nil
}

func (s *Server) applyConnectionAccess(ctx context.Context, user models.User, c models.Connection, dto *connectionDTO, access connectionAccess, names map[string]string) {
	dto.Owned = c.OwnerID == user.ID
	dto.Access = string(models.AccessView)
	if dto.Owned {
		dto.Access = "owner"
		dto.SharedByMe = access.sharedByMe[c.ID]
	} else if g, ok := access.grantsToMe[c.ID]; ok {
		dto.Access = string(g.Access)
		dto.SharedWithMe = true
		dto.OwnerName = s.displayName(ctx, c.OwnerID, names)
	}
	dto.CanManage = s.canAdminConnection(user, c)
	dto.CanAdminSettings = !dto.CanManage && user.HasRole(models.RoleAdmin) && s.deps.Connections.HasAdminOnly(c.Protocol)
	dto.CanShare = dto.Owned
}

// connectionSummary is the list entry for a single connection, as returned
// after creating or duplicating one.
func (s *Server) connectionSummary(ctx context.Context, user models.User, c models.Connection) connectionDTO {
	dto := s.toConnectionDTO(c)
	access := connectionAccess{grantsToMe: map[string]models.Grant{}, sharedByMe: map[string]bool{}}
	if c.OwnerID == user.ID {
		if grants, err := s.deps.Store.Grants.ListByConnection(ctx, c.ID); err == nil && len(grants) > 0 {
			access.sharedByMe[c.ID] = true
		}
	} else if g, err := s.deps.Store.Grants.Get(ctx, c.ID, user.ID); err == nil {
		access.grantsToMe[c.ID] = g
	}
	s.applyConnectionAccess(ctx, user, c, &dto, access, map[string]string{})
	return dto
}

// displayName resolves a user id to a display label (display name, else username),
// memoized in cache to avoid repeated lookups across a list.
func (s *Server) displayName(ctx context.Context, userID string, cache map[string]string) string {
	if userID == "" {
		return ""
	}
	if n, ok := cache[userID]; ok {
		return n
	}
	n := ""
	if u, err := s.deps.Store.Users.GetByID(ctx, userID); err == nil {
		if n = u.DisplayName; n == "" {
			n = u.Username
		}
	}
	cache[userID] = n
	return n
}

// accessibleConnections returns the connections a user owns or has a grant on.
func (s *Server) accessibleConnections(ctx context.Context, user models.User) ([]models.Connection, error) {
	access, err := s.loadConnectionAccess(ctx, user)
	return access.conns, err
}

func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	user, _ := userFrom(r.Context())
	var kinds []string
	if raw := r.URL.Query().Get("kind"); raw != "" {
		kinds = strings.Split(raw, ",")
	}
	protocol := r.URL.Query().Get("protocol")

	summaries, err := s.deps.Credentials.ListUsable(r.Context(), user.ID, kinds, protocol)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if summaries == nil {
		summaries = []models.CredentialSummary{}
	}
	names := map[string]string{}
	for i := range summaries {
		if summaries[i].OwnerID != "" && summaries[i].OwnerID != user.ID {
			summaries[i].OwnerName = s.displayName(r.Context(), summaries[i].OwnerID, names)
		}
	}
	writeJSON(w, http.StatusOK, summaries)
}
