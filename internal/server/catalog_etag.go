package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"

	"github.com/charlesng35/shellcn/internal/models"
)

// catalogNotModified answers a catalog read from its version alone: it sets an
// ETag naming the user and the catalog versions they can see, and writes 304
// when the client already holds that version. Agent reachability is not part of
// the version; clients that track it re-read without If-None-Match.
func (s *Server) catalogNotModified(w http.ResponseWriter, r *http.Request, user models.User) bool {
	if s.deps.Store.CatalogVersions == nil {
		return false
	}
	v, err := s.deps.Store.CatalogVersions.Get(r.Context(), user.ID)
	if err != nil {
		return false
	}
	// Plugin versions are part of it: whether a recorded health shows depends on them.
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%d|%d|%s", user.ID, v.Global, v.User, s.pluginIdentities()))
	etag := `"` + hex.EncodeToString(sum[:12]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, no-cache")
	if etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

func etagMatches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == etag || candidate == "*" {
			return true
		}
	}
	return false
}

func (s *Server) pluginIdentities() string {
	if s.deps.Plugins == nil {
		return ""
	}
	return strings.Join(s.deps.Plugins.Identities(), ",")
}
