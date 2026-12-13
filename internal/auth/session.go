package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/charlesng35/shellcn/internal/app"
)

const (
	// SessionCookieName carries the signed stateless browser session JWT on
	// plain HTTP; over HTTPS the __Host- form is used (see SessionCookieNameFor).
	SessionCookieName = "shellcn_session"
	// CSRFHeader is where state-changing HTTP requests echo the CSRF token.
	CSRFHeader = "X-CSRF-Token"
	// DefaultSessionTTL is how long a platform session lives.
	DefaultSessionTTL = 24 * time.Hour
	// MFAChallengeTTL bounds how long a password-verified user has to complete the
	// second factor before they must sign in again.
	MFAChallengeTTL = 5 * time.Minute
	sessionIssuer   = app.SessionIssuer
	purposeMFA      = "mfa"
)

// Session is one authenticated browser session.
type Session struct {
	ID             string
	UserID         string
	CSRFToken      string
	SessionVersion int
	ExpiresAt      time.Time
}

type sessionClaims struct {
	CSRFToken      string `json:"csrf"`
	SessionVersion int    `json:"ver"`
	jwt.RegisteredClaims
}

// RevocationStore keeps signed-out sessions where every instance, and this one
// after a restart, can see them.
type RevocationStore interface {
	Revoke(ctx context.Context, digest string, expiresAt time.Time) error
	Revoked(ctx context.Context, digest string, now time.Time) (bool, error)
	DeleteExpired(ctx context.Context, now time.Time) (int64, error)
}

// revocationLookupTimeout bounds the store read behind each request's session
// check.
const revocationLookupTimeout = 2 * time.Second

// SessionManager signs and verifies stateless browser session JWTs. Sign-outs
// are kept in memory and, once a RevocationStore is set, in the store too.
type SessionManager struct {
	key     []byte
	ttl     time.Duration
	mu      sync.Mutex
	revoked map[string]revocation
	store   RevocationStore
}

type revocation struct {
	until time.Time
	// persisted means the store holds it, so a repeat sign-out of the same
	// token writes nothing.
	persisted bool
}

// UseRevocationStore makes sign-outs outlive this process and reach every
// instance sharing the store.
func (m *SessionManager) UseRevocationStore(store RevocationStore) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.store = store
}

// NewSessionManager returns a manager with an ephemeral signing key. Production
// code should use NewSessionManagerWithKey so sessions survive process restarts.
func NewSessionManager(ttl time.Duration) *SessionManager {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return NewSessionManagerWithKey(ttl, key)
}

// NewSessionManagerWithKey returns a JWT session manager with a stable HMAC key.
func NewSessionManagerWithKey(ttl time.Duration, key []byte) *SessionManager {
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	if len(key) < 32 {
		panic("auth: JWT signing key must be at least 32 bytes")
	}
	return &SessionManager{key: append([]byte(nil), key...), ttl: ttl, revoked: map[string]revocation{}}
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic("auth: crypto/rand failed: " + err.Error())
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Create starts a new stateless session for userID, returning its signed JWT.
func (m *SessionManager) Create(userID string, sessionVersion ...int) Session {
	now := time.Now()
	version := 0
	if len(sessionVersion) > 0 {
		version = sessionVersion[0]
	}
	s := Session{
		UserID:         userID,
		CSRFToken:      randomToken(),
		SessionVersion: version,
		ExpiresAt:      now.Add(m.ttl),
	}
	claims := sessionClaims{
		CSRFToken:      s.CSRFToken,
		SessionVersion: version,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    sessionIssuer,
			Subject:   userID,
			ID:        randomToken(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(s.ExpiresAt),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.key)
	if err != nil {
		panic("auth: sign session JWT: " + err.Error())
	}
	s.ID = token
	return s
}

// Get validates a signed session JWT.
func (m *SessionManager) Get(tokenString string) (Session, bool) {
	if m.isRevoked(tokenString) {
		return Session{}, false
	}
	claims := &sessionClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.key, nil
	}, jwt.WithIssuer(sessionIssuer))
	if err != nil || !token.Valid {
		return Session{}, false
	}
	if claims.Subject == "" || claims.CSRFToken == "" || claims.ExpiresAt == nil {
		return Session{}, false
	}
	return Session{
		ID:             tokenString,
		UserID:         claims.Subject,
		CSRFToken:      claims.CSRFToken,
		SessionVersion: claims.SessionVersion,
		ExpiresAt:      claims.ExpiresAt.Time,
	}, true
}

type mfaClaims struct {
	Purpose string `json:"purpose"`
	jwt.RegisteredClaims
}

// CreateMFAChallenge issues a short-lived token proving a user passed the
// password step; it carries no CSRF token, so it can never be used as a session.
func (m *SessionManager) CreateMFAChallenge(userID string) (string, time.Time) {
	now := time.Now()
	expiresAt := now.Add(MFAChallengeTTL)
	claims := mfaClaims{
		Purpose: purposeMFA,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    sessionIssuer,
			Subject:   userID,
			ID:        randomToken(),
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(m.key)
	if err != nil {
		panic("auth: sign MFA challenge: " + err.Error())
	}
	return token, expiresAt
}

// ParseMFAChallenge validates a challenge token and returns the pending user id.
func (m *SessionManager) ParseMFAChallenge(tokenString string) (string, bool) {
	claims := &mfaClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return m.key, nil
	}, jwt.WithIssuer(sessionIssuer))
	if err != nil || !token.Valid || claims.Purpose != purposeMFA || claims.Subject == "" {
		return "", false
	}
	return claims.Subject, true
}

// Destroy revokes one browser session token for the remainder of its lifetime.
// The error reports a revocation the store did not keep; this instance still
// refuses the token.
func (m *SessionManager) Destroy(tokenString string) error {
	if tokenString == "" {
		return nil
	}
	digest := SessionDigest(tokenString)
	m.mu.Lock()
	known, ok := m.revoked[digest]
	store := m.store
	if !ok {
		known = revocation{until: m.expiryOf(tokenString)}
		m.revoked[digest] = known
	}
	m.mu.Unlock()
	if store == nil || known.persisted {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), revocationLookupTimeout)
	defer cancel()
	if err := store.Revoke(ctx, digest, known.until); err != nil {
		return fmt.Errorf("persist sign-out: %w", err)
	}
	m.mu.Lock()
	if r, ok := m.revoked[digest]; ok {
		r.persisted = true
		m.revoked[digest] = r
	}
	m.mu.Unlock()
	return nil
}

// expiryOf is when the token would stop working anyway; a token that does not
// parse is kept for a full session lifetime.
func (m *SessionManager) expiryOf(tokenString string) time.Time {
	claims := &sessionClaims{}
	_, _, err := jwt.NewParser().ParseUnverified(tokenString, claims)
	if err == nil && claims.ExpiresAt != nil {
		return claims.ExpiresAt.Time
	}
	return time.Now().Add(m.ttl)
}

// RevokedDigest reports whether the session with this digest was destroyed,
// here or on any instance sharing the store. The error means the store could
// not answer; each caller decides what that means for it, and a request must
// treat it as revoked so an outage cannot undo a sign-out.
func (m *SessionManager) RevokedDigest(ctx context.Context, digest string) (bool, error) {
	now := time.Now()
	m.mu.Lock()
	known, ok := m.revoked[digest]
	store := m.store
	m.mu.Unlock()
	if ok && now.Before(known.until) {
		return true, nil
	}
	if store == nil {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, revocationLookupTimeout)
	defer cancel()
	return store.Revoked(ctx, digest, now)
}

// RevokedForRequest is RevokedDigest for a request: a store that cannot answer
// refuses the session.
func (m *SessionManager) RevokedForRequest(ctx context.Context, digest string) bool {
	revoked, err := m.RevokedDigest(ctx, digest)
	return revoked || err != nil
}

func (m *SessionManager) isRevoked(tokenString string) bool {
	return m.RevokedForRequest(context.Background(), SessionDigest(tokenString))
}

// Prune drops expired sign-outs, from memory and from the store.
func (m *SessionManager) Prune(ctx context.Context, now time.Time) error {
	m.mu.Lock()
	for digest, r := range m.revoked {
		if !now.Before(r.until) {
			delete(m.revoked, digest)
		}
	}
	store := m.store
	m.mu.Unlock()
	if store == nil {
		return nil
	}
	_, err := store.DeleteExpired(ctx, now)
	return err
}

// ValidateCSRF reports whether the request carries the session's CSRF token.
func (s Session) ValidateCSRF(r *http.Request) bool {
	got := r.Header.Get(CSRFHeader)
	if got == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.CSRFToken)) == 1
}

// SessionCookieNameFor names the session cookie. Over HTTPS the __Host- prefix
// makes browsers refuse a copy set with a Domain or a narrower Path, so a
// sibling origin cannot shadow it.
func SessionCookieNameFor(secure bool) string {
	if secure {
		return "__Host-" + SessionCookieName
	}
	return SessionCookieName
}

// SetSessionCookie writes the HttpOnly, SameSite=Strict session cookie. Secure
// (and the __Host- name) is used when the request is served over TLS.
func SetSessionCookie(w http.ResponseWriter, s Session, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieNameFor(secure),
		Value:    s.ID,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		Expires:  s.ExpiresAt,
	})
}

// ClearSessionCookie expires the session cookie on logout.
func ClearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieNameFor(secure),
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}
