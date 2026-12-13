package server

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/charlesng35/shellcn/internal/store"
)

// connectionGoneHeader marks a 404/403 from a connection route that means the
// connection itself is gone for this user (deleted, or their grant revoked), as
// opposed to a missing resource inside it or a single refused action.
const connectionGoneHeader = "X-ShellCN-Connection"

func (s *Server) markConnectionGone(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&goneWriter{ResponseWriter: w, s: s, r: r}, r)
	})
}

type goneWriter struct {
	http.ResponseWriter
	s     *Server
	r     *http.Request
	wrote bool
}

func (g *goneWriter) WriteHeader(code int) {
	if !g.wrote {
		g.wrote = true
		if code == http.StatusNotFound || code == http.StatusForbidden {
			if id := connectionRouteID(g.r); id != "" && g.s.connectionGone(g.r.Context(), id) {
				g.Header().Set(connectionGoneHeader, "gone")
			}
		}
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *goneWriter) Write(b []byte) (int, error) {
	if !g.wrote {
		g.WriteHeader(http.StatusOK)
	}
	return g.ResponseWriter.Write(b)
}

func (g *goneWriter) Unwrap() http.ResponseWriter { return g.ResponseWriter }

func (g *goneWriter) Flush() {
	_ = http.NewResponseController(g.ResponseWriter).Flush()
}

func (g *goneWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	g.wrote = true
	return http.NewResponseController(g.ResponseWriter).Hijack()
}

// connectionRouteID is the {id} of a /api/connections/{id}/... route. Routing
// has filled the shared route context by the time a handler writes.
func connectionRouteID(r *http.Request) string {
	rctx := chi.RouteContext(r.Context())
	if rctx == nil || !strings.HasPrefix(rctx.RoutePattern(), "/api/connections/{id}") {
		return ""
	}
	return rctx.URLParam("id")
}

func (s *Server) connectionGone(ctx context.Context, connID string) bool {
	user, ok := userFrom(ctx)
	if !ok {
		return false
	}
	conn, err := s.deps.Store.Connections.Get(ctx, connID)
	if err != nil {
		return errors.Is(err, store.ErrNotFound)
	}
	if conn.OwnerID == user.ID {
		return false
	}
	_, err = s.deps.Store.Grants.Get(ctx, connID, user.ID)
	return errors.Is(err, store.ErrNotFound)
}
