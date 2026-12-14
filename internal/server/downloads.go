package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/auth"
	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type downloadTicketRequest struct {
	RouteID string            `json:"routeId"`
	Params  map[string]string `json:"params"`
	Body    json.RawMessage   `json:"body"`
}

// handleMintDownload captures a route invocation so the browser can fetch its
// result with a plain navigation. The download then streams straight to disk
// instead of being buffered in the tab as a blob.
func (s *Server) handleMintDownload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")

	var req downloadTicketRequest
	if err := decodeTicketRequest(w, r, &req); err != nil || req.RouteID == "" {
		writeError(w, s.deps.Logger, ticketRequestError(err))
		return
	}
	res, err := s.resolveRoute(ctx, user, connID, req.RouteID, req.Params)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if !downloadable(res.route) {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: %s is not a download", plugin.ErrInvalidInput, req.RouteID))
		return
	}
	if res.route.Critical || res.route.CriticalWhen != nil {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: %s is critical, and a download cannot carry its typed confirmation", plugin.ErrInvalidInput, req.RouteID))
		return
	}
	token, expires, err := s.deps.Tickets.MintDownload(ctx, auth.DownloadTicket{
		ConnectionID: connID, RouteID: req.RouteID, UserID: user.ID, Params: req.Params, Body: req.Body,
	})
	if err != nil {
		s.writeMintError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ticketResponse{Ticket: token, ExpiresAt: expires})
}

// downloadable reports whether a ticket may replay rt as a browser download.
// A ticket runs its route on a plain GET, so only reads qualify: GET routes and
// safe ones (an archive built by a POST). A write must never ride a ticket.
func downloadable(rt plugin.Route) bool {
	if rt.IsStream() {
		return false
	}
	return rt.Method == plugin.MethodGet || rt.Risk == plugin.RiskSafe
}

// handleDownload redeems a download ticket and runs the captured route through
// the normal authorization, validation and audit path.
func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	user, _ := userFrom(ctx)
	connID := chi.URLParam(r, "id")

	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	if s.proxyIfRemoteLeaseHolder(w, r, conn, user.ID) {
		return
	}
	ticket, err := s.deps.Tickets.RedeemDownload(ctx, r.URL.Query().Get("ticket"), connID, user.ID)
	if err != nil {
		writeError(w, s.deps.Logger, plugin.ErrUnauthorized)
		return
	}
	res, err := s.resolveRoute(ctx, user, connID, ticket.RouteID, ticket.Params)
	if err != nil {
		if res.route.ID != "" {
			s.auditEvent(ctx, res, models.AuditDenied, err)
			s.incAuthzFailure(err)
		}
		writeError(w, s.deps.Logger, err)
		return
	}
	if !downloadable(res.route) {
		writeError(w, s.deps.Logger, plugin.ErrInvalidInput)
		return
	}

	ctx, cancel := routeContext(ctx, res.route)
	defer cancel()
	handle, err := s.acquireSession(ctx, res)
	if err != nil {
		s.auditEvent(ctx, res, models.AuditError, err)
		writeError(w, s.deps.Logger, err)
		return
	}
	rc := plugin.NewRequestContext(ctx, toPluginUser(user), handle, res.params, nil, ticket.Body).
		WithStorage(s.pluginStorage(res)).
		WithProxyPrefix(connProxyPrefix(res.conn.ID)).
		WithPermissionCheck(s.permissionCheck(res))
	result, params, err := s.execute(ctx, res, rc, "")
	if err != nil {
		writeError(w, s.deps.Logger, err)
		return
	}
	dl, ok := result.(*plugin.Download)
	if !ok {
		writeError(w, s.deps.Logger, fmt.Errorf("%w: %s does not return a file", plugin.ErrInvalidInput, res.route.ID))
		return
	}
	s.serveDownload(ctx, w, r, res, params, dl)
}

// maxTicketRequest bounds a download or export mint request. The invocation is
// stored until redeemed, and real downloads carry a few paths or a query, not
// megabytes.
const maxTicketRequest = 1 << 20

// writeMintError answers a refused mint: too many open links is 429, a body
// past maxTicketRequest is 413.
func (s *Server) writeMintError(w http.ResponseWriter, err error) {
	if errors.Is(err, auth.ErrTooManyTickets) {
		writeJSON(w, http.StatusTooManyRequests, errorEnvelope{Error: fmt.Sprintf("you have %d download links not yet used; wait a minute for them to expire", auth.MaxOpenTickets)})
		return
	}
	writeError(w, s.deps.Logger, err)
}

func decodeTicketRequest(w http.ResponseWriter, r *http.Request, into any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxTicketRequest)).Decode(into)
}

func ticketRequestError(err error) error {
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		return fmt.Errorf("%w: a download request is limited to %d KiB", plugin.ErrTooLarge, maxTicketRequest>>10)
	}
	return plugin.ErrInvalidInput
}
