package server

import (
	"net/http"
	"slices"
)

// secureRequest reports whether browsers reach the app over HTTPS. A
// configured public URL is authoritative; otherwise the request decides,
// believing forwarded headers only from trusted proxies.
func (s *Server) secureRequest(r *http.Request) bool {
	if u := s.deps.PublicURL; u != nil {
		return u.Scheme == "https"
	}
	return isTLS(r)
}

// publicScheme is secure or plain to match secureRequest.
func (s *Server) publicScheme(r *http.Request, secure, plain string) string {
	if s.secureRequest(r) {
		return secure
	}
	return plain
}

// publicHost is the host browsers use for the app in generated links.
func (s *Server) publicHost(r *http.Request) string {
	if u := s.deps.PublicURL; u != nil {
		return u.Host
	}
	return requestHost(r)
}

// publicOrigins is the app's configured public origin, trusted even when a
// reverse proxy rewrites Host so that Origin no longer matches it.
func (s *Server) publicOrigins() []string {
	if s.deps.PublicURL == nil {
		return nil
	}
	return []string{s.deps.PublicURL.Scheme + "://" + s.deps.PublicURL.Host}
}

func (s *Server) wsAllowedHosts() []string {
	if s.deps.PublicURL == nil {
		return s.deps.AllowedOrigins
	}
	return append(slices.Clone(s.deps.AllowedOrigins), s.deps.PublicURL.Host)
}
