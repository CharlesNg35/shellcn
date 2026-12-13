package pvefake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAVNCTicketOpensOneConsoleOfItsOwnGuest(t *testing.T) {
	s := New()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	issue := func() string {
		resp, err := http.Post(srv.URL+api+"/nodes/pve/qemu/100/vncproxy", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out struct {
			Data struct{ Port, Ticket string }
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Data.Port != "5900" || out.Data.Ticket == "" {
			t.Fatalf("vncproxy = %+v, %v", out, err)
		}
		return out.Data.Ticket
	}
	open := func(vmid, ticket string) int {
		u := srv.URL + api + "/nodes/pve/qemu/" + vmid + "/vncwebsocket?port=5900&vncticket=" + url.QueryEscape(ticket)
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	if got := open("100", "PVEVNC:forged"); got != http.StatusUnauthorized {
		t.Fatalf("forged ticket: %d, want 401", got)
	}
	ticket := issue()
	if got := open("9000", ticket); got != http.StatusUnauthorized {
		t.Fatalf("another guest's ticket: %d, want 401", got)
	}
	// A plain GET is no websocket, but the ticket is spent all the same.
	if got := open("100", ticket); got == http.StatusUnauthorized {
		t.Fatal("a fresh ticket was refused")
	}
	if got := open("100", ticket); got != http.StatusUnauthorized {
		t.Fatalf("reused ticket: %d, want 401", got)
	}

	resp, err := http.Post(srv.URL+api+"/nodes/pve/qemu/9000/vncproxy", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusInternalServerError {
		t.Fatalf("vncproxy of a stopped template: %d, want refused", resp.StatusCode)
	}
}
