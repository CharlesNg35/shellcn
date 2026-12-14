package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/charlesng35/shellcn/internal/models"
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

var errNoDownloadStore = errors.New("auth: download tickets need a download ticket store")

// MaxOpenTickets bounds the download and export tickets one user may hold
// unredeemed, so minting cannot fill the store.
const MaxOpenTickets = 32

// ErrTooManyTickets is returned when a user already holds MaxOpenTickets.
var ErrTooManyTickets = errors.New("too many open download links")

// MintDownload stores t and returns an opaque single-use ticket for it. The
// invocation stays on the server: only the ticket travels in the download URL,
// so a request body never reaches access logs or URL length limits.
func (s *TicketStore) MintDownload(ctx context.Context, t DownloadTicket) (token string, expiresAt time.Time, err error) {
	return s.mintStored(ctx, downloadPurpose, s.ttl, t)
}

// MintExport issues a single-use export ticket bound to its user, connection
// and browser session, valid for ExportTicketTTL.
func (s *TicketStore) MintExport(ctx context.Context, t DownloadTicket) (token string, expiresAt time.Time, err error) {
	return s.mintStored(ctx, exportPurpose, ExportTicketTTL, t)
}

func (s *TicketStore) mintStored(ctx context.Context, purpose string, ttl time.Duration, t DownloadTicket) (token string, expiresAt time.Time, err error) {
	if s.downloads == nil {
		return "", time.Time{}, errNoDownloadStore
	}
	now := time.Now()
	open, err := s.downloads.CountOpen(ctx, t.UserID, now)
	if err != nil {
		return "", time.Time{}, err
	}
	if open >= MaxOpenTickets {
		return "", time.Time{}, ErrTooManyTickets
	}
	expiresAt = now.Add(ttl)
	token = randomToken()
	err = s.downloads.Create(ctx, &models.DownloadTicket{
		TicketHash:   downloadTicketHash(token),
		Purpose:      purpose,
		UserID:       t.UserID,
		ConnectionID: t.ConnectionID,
		RouteID:      t.RouteID,
		Session:      t.Session,
		Params:       cloneParams(t.Params),
		Body:         t.Body,
		ExpiresAt:    expiresAt,
	}, now)
	if err != nil {
		return "", time.Time{}, err
	}
	return token, expiresAt, nil
}

// RedeemDownload consumes a download ticket for the given connection and user.
// Any failure, including a ticket bound to someone else, returns
// ErrTicketInvalid, and the ticket is spent either way.
func (s *TicketStore) RedeemDownload(ctx context.Context, token, connectionID, userID string) (DownloadTicket, error) {
	return s.redeemStored(ctx, downloadPurpose, token, connectionID, userID, "")
}

// RedeemExport consumes an export ticket for the given connection, user and
// browser session.
func (s *TicketStore) RedeemExport(ctx context.Context, token, connectionID, userID, session string) (DownloadTicket, error) {
	return s.redeemStored(ctx, exportPurpose, token, connectionID, userID, session)
}

func (s *TicketStore) redeemStored(ctx context.Context, purpose, token, connectionID, userID, session string) (DownloadTicket, error) {
	if s.downloads == nil || token == "" {
		return DownloadTicket{}, ErrTicketInvalid
	}
	t, err := s.downloads.Take(ctx, downloadTicketHash(token), time.Now())
	if err != nil ||
		t.Purpose != purpose ||
		t.Session != session ||
		t.ConnectionID != connectionID ||
		t.UserID != userID ||
		t.RouteID == "" {
		return DownloadTicket{}, ErrTicketInvalid
	}
	return DownloadTicket{
		ConnectionID: t.ConnectionID,
		RouteID:      t.RouteID,
		UserID:       t.UserID,
		Params:       t.Params,
		Body:         t.Body,
		Session:      t.Session,
	}, nil
}

func downloadTicketHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// PurgeExpiredDownloads drops expired download and export tickets.
func (s *TicketStore) PurgeExpiredDownloads(ctx context.Context) error {
	if s.downloads == nil {
		return nil
	}
	return s.downloads.DeleteExpired(ctx, time.Now())
}
