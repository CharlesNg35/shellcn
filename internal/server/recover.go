package server

import (
	"net/http"

	"github.com/charlesng35/shellcn/internal/telemetry"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// recoverPanics answers a handler panic with a 500 carrying the request ref.
// Unlike chi's Recoverer it never logs the panic value itself: a plugin's
// value can hold a credential or a remote payload.
func (s *Server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			rec := recover()
			if rec == nil {
				return
			}
			if rec == http.ErrAbortHandler { //nolint:errorlint,err113 // net/http's own sentinel, compared as chi does
				panic(rec)
			}
			ref := telemetry.RequestID(r.Context())
			plugin.LogPanic(s.deps.Logger.With("ref", ref, "method", r.Method, "path", r.URL.Path), "http handler", rec)
			if r.Header.Get("Connection") == "Upgrade" {
				return
			}
			writeJSON(w, http.StatusInternalServerError, errorEnvelope{Error: "Internal Server Error (ref " + ref + ")"})
		}()
		next.ServeHTTP(w, r)
	})
}
