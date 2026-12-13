package auth_test

import (
	"context"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
)

// A ticket presented from the wrong session or as the wrong kind is spent:
// whoever holds a leaked link gets one failed try, not a second chance.
func TestAnExportTicketIsBoundToItsSessionAndSpentOnce(t *testing.T) {
	ctx := context.Background()
	s := newTicketStore(t, time.Minute)
	ticket := auth.DownloadTicket{ConnectionID: "c1", RouteID: "r.list", UserID: "u1", Session: "sid-a", Body: []byte(`{}`)}
	mint := func() string {
		t.Helper()
		tok, expires, err := s.MintExport(ctx, ticket)
		if err != nil {
			t.Fatal(err)
		}
		if ttl := time.Until(expires); ttl > auth.ExportTicketTTL || ttl < auth.ExportTicketTTL-5*time.Second {
			t.Fatalf("ttl %v", ttl)
		}
		return tok
	}

	tok := mint()
	if _, err := s.RedeemExport(ctx, tok, "c1", "u1", "sid-b"); err == nil {
		t.Fatal("redeemed from another browser session")
	}
	if _, err := s.RedeemExport(ctx, tok, "c1", "u1", "sid-a"); err == nil {
		t.Fatal("a ticket tried from another session must be spent")
	}

	tok = mint()
	if _, err := s.RedeemDownload(ctx, tok, "c1", "u1"); err == nil {
		t.Fatal("an export ticket redeemed as a download")
	}

	tok = mint()
	got, err := s.RedeemExport(ctx, tok, "c1", "u1", "sid-a")
	if err != nil || got.RouteID != "r.list" || string(got.Body) != `{}` || got.Session != "sid-a" {
		t.Fatalf("redeem: %+v %v", got, err)
	}
	if _, err := s.RedeemExport(ctx, tok, "c1", "u1", "sid-a"); err == nil {
		t.Fatal("redeemed twice")
	}

	dl, _, err := s.MintDownload(ctx, auth.DownloadTicket{ConnectionID: "c1", RouteID: "r.get", UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.RedeemExport(ctx, dl, "c1", "u1", ""); err == nil {
		t.Fatal("a download ticket redeemed as an export")
	}
}
