package auth_test

import (
	"testing"
	"time"

	"github.com/charlesng35/shellcn/internal/auth"
)

func TestAnExportTicketIsBoundToItsSessionAndSpentOnce(t *testing.T) {
	s := newTicketStore(t, time.Minute)
	ticket := auth.DownloadTicket{ConnectionID: "c1", RouteID: "r.list", UserID: "u1", Session: "sid-a", Body: []byte(`{}`)}

	tok, expires := s.MintExport(ticket)
	if ttl := time.Until(expires); ttl > auth.ExportTicketTTL || ttl < auth.ExportTicketTTL-5*time.Second {
		t.Fatalf("ttl %v", ttl)
	}
	if _, err := s.RedeemExport(tok, "c1", "u1", "sid-b"); err == nil {
		t.Fatal("redeemed from another browser session")
	}
	if _, err := s.RedeemDownload(tok, "c1", "u1"); err == nil {
		t.Fatal("an export ticket redeemed as a download")
	}
	got, err := s.RedeemExport(tok, "c1", "u1", "sid-a")
	if err != nil || got.RouteID != "r.list" || string(got.Body) != `{}` {
		t.Fatalf("redeem: %+v %v", got, err)
	}
	if _, err := s.RedeemExport(tok, "c1", "u1", "sid-a"); err == nil {
		t.Fatal("redeemed twice")
	}

	dl, _ := s.MintDownload(auth.DownloadTicket{ConnectionID: "c1", RouteID: "r.get", UserID: "u1"})
	if _, err := s.RedeemExport(dl, "c1", "u1", ""); err == nil {
		t.Fatal("a download ticket redeemed as an export")
	}
}
