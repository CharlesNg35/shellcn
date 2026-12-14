package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/charlesng35/shellcn/internal/livelease"
)

const (
	// ProxyCookieName authenticates the proxy origin. It is scoped to one
	// connection's proxy path and never valid on the app origin.
	ProxyCookieName = "shellcn_proxy"
	// ProxyHostCookieName replaces ProxyCookieName on a per-connection proxy
	// host over https. A __Host- cookie can only be set by its own host, so a
	// proxied page on a sibling subdomain cannot plant another user's session.
	ProxyHostCookieName = "__Host-shellcn_proxy"
	// ProxyCodeTTL bounds the one-time code that carries a user from the app
	// origin to the proxy origin.
	ProxyCodeTTL = 30 * time.Second
	// MaxProxySessionTTL caps a proxy-origin session below the app session.
	MaxProxySessionTTL = 12 * time.Hour

	purposeProxyCode    = "proxy_code"
	purposeProxySession = "proxy_session"
)

// ErrProxyAuthInvalid covers every proxy code or proxy session failure.
var ErrProxyAuthInvalid = errors.New("auth: invalid proxy credential")

// ProxyGrant is what a proxy-origin credential proves: this user, through this
// app session, may use the proxy of this one connection until ExpiresAt.
type ProxyGrant struct {
	UserID         string
	ConnectionID   string
	SessionDigest  string
	SessionVersion int
	ExpiresAt      time.Time
}

type proxyClaims struct {
	Purpose        string `json:"purpose"`
	SessionDigest  string `json:"sid"`
	SessionVersion int    `json:"ver"`
	SessionExpiry  int64  `json:"sexp,omitempty"`
	// AppOrigin is the app origin that minted a code; only a window of that
	// origin may hand the code to the proxy origin.
	AppOrigin string `json:"org,omitempty"`
	jwt.RegisteredClaims
}

// ProxyAuth mints and verifies the credentials of the isolated proxy origin.
// The app session cookie is never accepted there; a user crosses over with a
// single-use code minted by an authenticated app request.
type ProxyAuth struct {
	key      []byte
	leases   livelease.LeaseRegistry
	instance livelease.InstanceRef
}

func NewProxyAuth(key []byte, leases livelease.LeaseRegistry, instance livelease.InstanceRef) *ProxyAuth {
	if len(key) < 32 {
		panic("auth: proxy signing key must be at least 32 bytes")
	}
	if leases == nil {
		panic("auth: proxy auth lease registry is required")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("shellcn proxy origin"))
	return &ProxyAuth{key: mac.Sum(nil), leases: leases, instance: instance}
}

// SessionDigest identifies an app session without carrying the session itself.
func SessionDigest(token string) string {
	sum := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// MintCode issues the one-time code that opens connectionID's proxy for sess,
// to be handed over by a window of appOrigin.
func (p *ProxyAuth) MintCode(sess Session, connectionID, appOrigin string) string {
	now := time.Now()
	return p.sign(proxyClaims{
		Purpose:        purposeProxyCode,
		AppOrigin:      appOrigin,
		SessionDigest:  SessionDigest(sess.ID),
		SessionVersion: sess.SessionVersion,
		SessionExpiry:  sess.ExpiresAt.Unix(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    sessionIssuer,
			Subject:   sess.UserID,
			ID:        randomToken(),
			Audience:  []string{connectionID},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ProxyCodeTTL)),
		},
	})
}

// RedeemCode verifies and consumes a code for connectionID that a window of
// appOrigin handed over.
func (p *ProxyAuth) RedeemCode(ctx context.Context, code, connectionID, appOrigin string) (ProxyGrant, error) {
	claims, err := p.parse(code, purposeProxyCode, connectionID)
	if err != nil {
		return ProxyGrant{}, err
	}
	if claims.AppOrigin == "" || claims.AppOrigin != appOrigin {
		return ProxyGrant{}, ErrProxyAuthInvalid
	}
	ttl := time.Until(claims.ExpiresAt.Time)
	if ttl <= 0 || claims.ID == "" {
		return ProxyGrant{}, ErrProxyAuthInvalid
	}
	lease, err := p.leases.Claim(ctx, "proxy-code:"+claims.ID, p.instance, livelease.ClaimOptions{Mode: livelease.ClaimExclusive, TTL: ttl})
	if err != nil {
		return ProxyGrant{}, ErrProxyAuthInvalid
	}
	time.AfterFunc(ttl, func() { _ = lease.Release(context.Background()) })
	expires := time.Now().Add(MaxProxySessionTTL)
	if session := time.Unix(claims.SessionExpiry, 0); claims.SessionExpiry > 0 && session.Before(expires) {
		expires = session
	}
	return grantFrom(claims, expires), nil
}

// IssueSession signs the proxy-origin session for a redeemed grant.
func (p *ProxyAuth) IssueSession(g ProxyGrant) string {
	now := time.Now()
	return p.sign(proxyClaims{
		Purpose:        purposeProxySession,
		SessionDigest:  g.SessionDigest,
		SessionVersion: g.SessionVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    sessionIssuer,
			Subject:   g.UserID,
			ID:        randomToken(),
			Audience:  []string{g.ConnectionID},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(g.ExpiresAt),
		},
	})
}

// ParseSession verifies a proxy-origin session for connectionID.
func (p *ProxyAuth) ParseSession(token, connectionID string) (ProxyGrant, error) {
	claims, err := p.parse(token, purposeProxySession, connectionID)
	if err != nil {
		return ProxyGrant{}, err
	}
	return grantFrom(claims, claims.ExpiresAt.Time), nil
}

// SetProxyCookie stores a proxy session on the proxy origin, scoped to one
// connection's proxy path. Strict same-site keeps other sites from riding it.
// On a host of its own over https (ownHost) it is a __Host- cookie for the
// whole host instead, which sibling hosts cannot overwrite.
func SetProxyCookie(w http.ResponseWriter, token, path string, expires time.Time, secure, ownHost bool) {
	name := ProxyCookieName
	if ownHost && secure {
		name, path = ProxyHostCookieName, "/"
	}
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    token,
		Path:     path,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteStrictMode,
		Expires:  expires,
	})
}

func (p *ProxyAuth) sign(c proxyClaims) string {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(p.key)
	if err != nil {
		panic("auth: sign proxy JWT: " + err.Error())
	}
	return token
}

func (p *ProxyAuth) parse(token, purpose, connectionID string) (*proxyClaims, error) {
	claims := &proxyClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return p.key, nil
	}, jwt.WithIssuer(sessionIssuer), jwt.WithAudience(connectionID), jwt.WithExpirationRequired())
	if err != nil || !parsed.Valid || claims.Purpose != purpose || claims.Subject == "" || claims.SessionDigest == "" ||
		len(claims.Audience) != 1 || claims.Audience[0] != connectionID {
		return nil, ErrProxyAuthInvalid
	}
	return claims, nil
}

func grantFrom(c *proxyClaims, expires time.Time) ProxyGrant {
	return ProxyGrant{
		UserID:         c.Subject,
		ConnectionID:   c.Audience[0],
		SessionDigest:  c.SessionDigest,
		SessionVersion: c.SessionVersion,
		ExpiresAt:      expires,
	}
}
