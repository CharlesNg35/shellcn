package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// Vite names everything under assets/ by content hash, so those never change;
// anything else, the index.html shell above all, is revalidated so a deploy's
// new chunk names are picked up on the next load.
const (
	hashedAssetCache = "public, max-age=31536000, immutable"
	shellCache       = "no-cache"
)

// spaHandler serves the embedded SPA: a real asset is returned as-is; any other
// path falls back to index.html so client-side routing works on deep links.
func (s *Server) spaHandler() http.HandlerFunc {
	fileServer := http.FileServerFS(s.deps.StaticFS)
	return func(w http.ResponseWriter, r *http.Request) {
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "api" || strings.HasPrefix(clean, "api/") {
			writeJSON(w, http.StatusNotFound, errorEnvelope{Error: "not found"})
			return
		}
		if clean == "" {
			clean = "index.html"
		}
		info, err := fs.Stat(s.deps.StaticFS, clean)
		if err != nil || info.IsDir() {
			w.Header().Set("Cache-Control", shellCache)
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
			return
		}
		if strings.HasPrefix(clean, "assets/") {
			w.Header().Set("Cache-Control", hashedAssetCache)
		} else {
			w.Header().Set("Cache-Control", shellCache)
		}
		fileServer.ServeHTTP(w, r)
	}
}
