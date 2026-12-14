package server

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	connGrantCreateEvent = "connection.grant.create"
	connGrantDeleteEvent = "connection.grant.delete"
	credGrantCreateEvent = "credential.grant.create"
	credGrantDeleteEvent = "credential.grant.delete"
)

type grantRequest struct {
	// Admins pick a subject by id (autocomplete); operators, who cannot enumerate
	// users, share by exact email — exactly one is required.
	SubjectID string `json:"subjectId"`
	Email     string `json:"email"`
	Access    string `json:"access"`
}

// resolveGrantSubject maps a grant request to a target user id: a picked id, or
// an exact-email lookup.
func (s *Server) resolveGrantSubject(ctx context.Context, req grantRequest) (string, error) {
	if req.SubjectID != "" {
		if _, err := s.deps.Store.Users.GetByID(ctx, req.SubjectID); err != nil {
			return "", plugin.ErrInvalidInput
		}
		return req.SubjectID, nil
	}
	email := strings.TrimSpace(req.Email)
	if email == "" {
		return "", plugin.ErrInvalidInput
	}
	u, err := s.deps.Store.Users.GetByEmail(ctx, email)
	if err != nil {
		return "", plugin.ErrNotFound
	}
	return u.ID, nil
}

type grantDTO struct {
	ID          string `json:"id"`
	SubjectID   string `json:"subjectId"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	Access      string `json:"access"`
}

// isOwner gates sharing (grant create/list/revoke): only the resource owner may
// share. Admin is a user-management role and confers no access to others' shares.
func isOwner(user models.User, ownerID string) bool {
	return ownerID == user.ID
}

// subjectLabel resolves a subject id to its username/display name for display.
func (s *Server) subjectLabel(ctx context.Context, subjectID string) (string, string) {
	u, err := s.deps.Store.Users.GetByID(ctx, subjectID)
	if err != nil {
		return "", ""
	}
	return u.Username, u.DisplayName
}

// grantRow points at the fields every grant kind shares.
type grantRow struct {
	ID, SubjectID *string
	Access        *models.Access
}

// grantView is one grant of either kind, as the shared handlers see it.
type grantView struct {
	ID, SubjectID string
	Access        models.Access
}

func (r *grantRow) view() grantView {
	return grantView{ID: *r.ID, SubjectID: *r.SubjectID, Access: *r.Access}
}

// grantTarget is what grants hang off: a resource only its owner may share.
type grantTarget struct {
	load   func(ctx context.Context, id string) (resourceID, ownerID string, err error)
	list   func(ctx context.Context, resourceID string) ([]grantView, error)
	create func(ctx context.Context, resourceID, subjectID string, access models.Access) (grantView, error)
	grantPolicy
}

// grantTargets declares the two kinds of grant. Credentials confer view only:
// they never grant secret readback.
//
//nolint:dupl // one declaration per grant kind, side by side on purpose
func (s *Server) grantTargets() (connections, credentials grantTarget) {
	st := s.deps.Store
	connections = grantTargetOf(st.Connections.Get, st.Grants.ListByConnection, st.Grants.Create,
		func(c models.Connection) (string, string) { return c.ID, c.OwnerID },
		func(id string) models.Grant { return models.Grant{ID: uuid.NewString(), ConnectionID: id} },
		func(g *models.Grant) *grantRow { return &grantRow{&g.ID, &g.SubjectID, &g.Access} },
		grantPolicy{models.ConnectionGrantAccesses(), s.auditConnEvent, connGrantCreateEvent})
	credentials = grantTargetOf(st.Credentials.Get, st.CredentialGrants.ListByCredential, st.CredentialGrants.Create,
		func(c models.Credential) (string, string) { return c.ID, c.OwnerID },
		func(id string) models.CredentialGrant {
			return models.CredentialGrant{ID: uuid.NewString(), CredentialID: id}
		},
		func(g *models.CredentialGrant) *grantRow { return &grantRow{&g.ID, &g.SubjectID, &g.Access} },
		grantPolicy{models.CredentialGrantAccesses(), s.auditCredEvent, credGrantCreateEvent})
	return connections, credentials
}

// grantPolicy is what differs between grant kinds besides storage.
type grantPolicy struct {
	accesses    []models.Access
	audit       func(ctx context.Context, user models.User, resourceID, event string, risk plugin.RiskLevel, result models.AuditResult, err error)
	createEvent string
}

// grantTargetOf adapts a resource store and its grant store to a grantTarget.
// fields exposes a grant's id, subject and access by pointer, so one accessor
// both reads a stored grant and fills a new one.
func grantTargetOf[R, G any](
	get func(context.Context, string) (R, error),
	list func(context.Context, string) ([]G, error),
	insert func(context.Context, *G) error,
	ids func(R) (resourceID, ownerID string),
	blank func(resourceID string) G,
	fields func(*G) *grantRow,
	policy grantPolicy,
) grantTarget {
	return grantTarget{
		load: func(ctx context.Context, id string) (string, string, error) {
			res, err := get(ctx, id)
			resourceID, ownerID := ids(res)
			return resourceID, ownerID, err
		},
		list: func(ctx context.Context, id string) ([]grantView, error) {
			grants, err := list(ctx, id)
			views := make([]grantView, len(grants))
			for i := range grants {
				views[i] = fields(&grants[i]).view()
			}
			return views, err
		},
		create: func(ctx context.Context, id, subjectID string, access models.Access) (grantView, error) {
			g := blank(id)
			f := fields(&g)
			*f.SubjectID, *f.Access = subjectID, access
			err := insert(ctx, &g)
			return f.view(), err
		},
		grantPolicy: policy,
	}
}

func (s *Server) grantDTO(ctx context.Context, g grantView) grantDTO {
	username, display := s.subjectLabel(ctx, g.SubjectID)
	return grantDTO{ID: g.ID, SubjectID: g.SubjectID, Username: username, DisplayName: display, Access: string(g.Access)}
}

// ownedGrantTarget loads the resource named in the URL and checks the caller
// owns it. A refused write is audited under deniedEvent; a refused read ("") is not.
func (s *Server) ownedGrantTarget(w http.ResponseWriter, r *http.Request, t grantTarget, deniedEvent string) (models.User, string, bool) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	id, ownerID, err := t.load(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return user, "", false
	}
	if !isOwner(user, ownerID) {
		if deniedEvent != "" {
			t.audit(ctx, user, id, deniedEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		}
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return user, "", false
	}
	return user, id, true
}

func (s *Server) listGrants(w http.ResponseWriter, r *http.Request, t grantTarget) {
	_, id, ok := s.ownedGrantTarget(w, r, t, "")
	if !ok {
		return
	}
	ctx := r.Context()
	grants, err := t.list(ctx, id)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	out := make([]grantDTO, 0, len(grants))
	for _, g := range grants {
		out = append(out, s.grantDTO(ctx, g))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) createGrant(w http.ResponseWriter, r *http.Request, t grantTarget) {
	user, id, ok := s.ownedGrantTarget(w, r, t, t.createEvent)
	if !ok {
		return
	}
	req, access, ok := s.decodeGrant(w, r, t.accesses...)
	if !ok {
		return
	}
	ctx := r.Context()
	subjectID, err := s.resolveGrantSubject(ctx, req)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	g, err := t.create(ctx, id, subjectID, access)
	if err != nil {
		t.audit(ctx, user, id, t.createEvent, plugin.RiskWrite, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	t.audit(ctx, user, id, t.createEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusCreated, s.grantDTO(ctx, g))
}

// --- connection grants ------------------------------------------------------

func (s *Server) handleListConnectionGrants(w http.ResponseWriter, r *http.Request) {
	conn, _ := s.grantTargets()
	s.listGrants(w, r, conn)
}

func (s *Server) handleCreateConnectionGrant(w http.ResponseWriter, r *http.Request) {
	conn, _ := s.grantTargets()
	s.createGrant(w, r, conn)
}

func (s *Server) handleDeleteConnectionGrant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	conn, err := s.deps.Store.Connections.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !isOwner(user, conn.OwnerID) {
		s.auditConnEvent(ctx, user, conn.ID, connGrantDeleteEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	grantID := chi.URLParam(r, "grantId")
	grant, ok := connectionGrant(ctx, s.deps.Store.Grants, conn.ID, grantID)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	if err := s.deps.Store.Grants.Delete(ctx, grantID); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	s.recheckGrantee(ctx, conn.ID, grant.SubjectID)
	s.auditConnEvent(ctx, user, conn.ID, connGrantDeleteEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- credential grants ------------------------------------------------------

func (s *Server) handleListCredentialGrants(w http.ResponseWriter, r *http.Request) {
	_, cred := s.grantTargets()
	s.listGrants(w, r, cred)
}

func (s *Server) handleCreateCredentialGrant(w http.ResponseWriter, r *http.Request) {
	_, cred := s.grantTargets()
	s.createGrant(w, r, cred)
}

func (s *Server) handleDeleteCredentialGrant(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	cred, err := s.deps.Store.Credentials.Get(ctx, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !isOwner(user, cred.OwnerID) {
		s.auditCredEvent(ctx, user, cred.ID, credGrantDeleteEvent, plugin.RiskWrite, models.AuditDenied, plugin.ErrForbidden)
		writeError(w, s.deps.Logger, plugin.ErrForbidden)
		return
	}
	grantID := chi.URLParam(r, "grantId")
	grant, ok := credentialGrant(ctx, s.deps.Store.CredentialGrants, cred.ID, grantID)
	if !ok {
		writeError(w, s.deps.Logger, plugin.ErrNotFound)
		return
	}
	if err := s.deps.Store.CredentialGrants.Delete(ctx, grantID); err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	s.auditCredEvent(ctx, user, cred.ID, credGrantDeleteEvent, plugin.RiskWrite, models.AuditAllowed, nil)
	s.endCredentialUse(ctx, cred.ID, grant.SubjectID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func connectionGrant(ctx context.Context, grants storeGrantLister, connectionID, grantID string) (models.Grant, bool) {
	list, err := grants.ListByConnection(ctx, connectionID)
	if err != nil {
		return models.Grant{}, false
	}
	for _, g := range list {
		if g.ID == grantID {
			return g, true
		}
	}
	return models.Grant{}, false
}

func credentialGrant(ctx context.Context, grants storeCredentialGrantLister, credentialID, grantID string) (models.CredentialGrant, bool) {
	list, err := grants.ListByCredential(ctx, credentialID)
	if err != nil {
		return models.CredentialGrant{}, false
	}
	for _, g := range list {
		if g.ID == grantID {
			return g, true
		}
	}
	return models.CredentialGrant{}, false
}

type storeGrantLister interface {
	ListByConnection(context.Context, string) ([]models.Grant, error)
}

type storeCredentialGrantLister interface {
	ListByCredential(context.Context, string) ([]models.CredentialGrant, error)
}

// decodeGrant decodes the body and validates the access against the allowed set.
func (s *Server) decodeGrant(w http.ResponseWriter, r *http.Request, allowed ...models.Access) (grantRequest, models.Access, bool) {
	var req grantRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil ||
		(req.SubjectID == "" && strings.TrimSpace(req.Email) == "") {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return req, "", false
	}
	access := models.Access(req.Access)
	if slices.Contains(allowed, access) {
		return req, access, true
	}
	writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
	return req, "", false
}
