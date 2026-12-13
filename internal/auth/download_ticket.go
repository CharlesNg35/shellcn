package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/charlesng35/shellcn/internal/livelease"
)

const (
	downloadPurpose = "download_ticket"
	exportPurpose   = "export_ticket"
)

// ExportTicketTTL bounds how long an export link stays redeemable.
const ExportTicketTTL = 60 * time.Second

// DownloadTicket captures a route invocation (params plus request body) that a
// browser replays as a plain GET, so a file built by a POST route can stream
// straight to disk through the browser's own download manager.
type DownloadTicket struct {
	ConnectionID string
	RouteID      string
	UserID       string
	Params       map[string]string
	Body         []byte
	// Session, when set, binds the ticket to one browser session: a digest of
	// it, never the session token itself.
	Session string
}

type downloadClaims struct {
	Purpose string            `json:"purpose"`
	Route   string            `json:"route"`
	Params  map[string]string `json:"params,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	Session string            `json:"sid,omitempty"`
	jwt.RegisteredClaims
}

// MintDownload issues a single-use download ticket bound to its user and
// connection.
func (s *TicketStore) MintDownload(t DownloadTicket) (token string, expiresAt time.Time) {
	return s.mintRoute(downloadPurpose, s.ttl, t)
}

// MintExport issues a single-use export ticket bound to its user, connection
// and browser session, valid for ExportTicketTTL.
func (s *TicketStore) MintExport(t DownloadTicket) (token string, expiresAt time.Time) {
	return s.mintRoute(exportPurpose, ExportTicketTTL, t)
}

func (s *TicketStore) mintRoute(purpose string, ttl time.Duration, t DownloadTicket) (token string, expiresAt time.Time) {
	now := time.Now()
	expiresAt = now.Add(ttl)
	claims := downloadClaims{
		Purpose: purpose,
		Route:   t.RouteID,
		Params:  cloneParams(t.Params),
		Body:    t.Body,
		Session: t.Session,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    ticketIssuer,
			Subject:   t.UserID,
			ID:        randomToken(),
			Audience:  []string{t.ConnectionID},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	if err != nil {
		panic("auth: sign download ticket JWT: " + err.Error())
	}
	return token, expiresAt
}

// RedeemDownload validates and consumes a download ticket for the given
// connection and user. Any failure returns ErrTicketInvalid.
func (s *TicketStore) RedeemDownload(tokenString, connectionID, userID string) (DownloadTicket, error) {
	return s.redeemRoute(downloadPurpose, tokenString, connectionID, userID, "")
}

// RedeemExport validates and consumes an export ticket for the given
// connection, user and browser session.
func (s *TicketStore) RedeemExport(tokenString, connectionID, userID, session string) (DownloadTicket, error) {
	return s.redeemRoute(exportPurpose, tokenString, connectionID, userID, session)
}

func (s *TicketStore) redeemRoute(purpose, tokenString, connectionID, userID, session string) (DownloadTicket, error) {
	claims := &downloadClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.key, nil
	}, jwt.WithIssuer(ticketIssuer), jwt.WithAudience(connectionID))
	if err != nil ||
		!token.Valid ||
		claims.Purpose != purpose ||
		claims.Session != session ||
		claims.Subject != userID ||
		claims.Route == "" ||
		claims.ID == "" ||
		claims.ExpiresAt == nil ||
		!sameAudience(claims.Audience, []string{connectionID}) {
		return DownloadTicket{}, ErrTicketInvalid
	}
	ttl := time.Until(claims.ExpiresAt.Time)
	if ttl <= 0 {
		return DownloadTicket{}, ErrTicketInvalid
	}
	lease, err := s.leases.Claim(context.Background(), "ticket:"+claims.ID, s.instance, livelease.ClaimOptions{Mode: livelease.ClaimExclusive, TTL: ttl})
	if err != nil {
		return DownloadTicket{}, ErrTicketInvalid
	}
	time.AfterFunc(ttl, func() { _ = lease.Release(context.Background()) })
	return DownloadTicket{
		ConnectionID: connectionID,
		RouteID:      claims.Route,
		UserID:       userID,
		Params:       claims.Params,
		Body:         claims.Body,
		Session:      claims.Session,
	}, nil
}
