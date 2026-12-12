package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/charlesng35/shellcn/internal/livelease"
)

const downloadPurpose = "download_ticket"

// DownloadTicket captures a route invocation (params plus request body) that a
// browser replays as a plain GET, so a file built by a POST route can stream
// straight to disk through the browser's own download manager.
type DownloadTicket struct {
	ConnectionID string
	RouteID      string
	UserID       string
	Params       map[string]string
	Body         []byte
}

type downloadClaims struct {
	Purpose string            `json:"purpose"`
	Route   string            `json:"route"`
	Params  map[string]string `json:"params,omitempty"`
	Body    []byte            `json:"body,omitempty"`
	jwt.RegisteredClaims
}

// MintDownload issues a single-use download ticket bound to its user and
// connection.
func (s *TicketStore) MintDownload(t DownloadTicket) (token string, expiresAt time.Time) {
	now := time.Now()
	expiresAt = now.Add(s.ttl)
	claims := downloadClaims{
		Purpose: downloadPurpose,
		Route:   t.RouteID,
		Params:  cloneParams(t.Params),
		Body:    t.Body,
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
	claims := &downloadClaims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return s.key, nil
	}, jwt.WithIssuer(ticketIssuer), jwt.WithAudience(connectionID))
	if err != nil ||
		!token.Valid ||
		claims.Purpose != downloadPurpose ||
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
	}, nil
}
