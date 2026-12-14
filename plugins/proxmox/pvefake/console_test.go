package pvefake

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestAVNCTicketOpensOneConsoleOfItsOwnGuest(t *testing.T) {
	s := New()
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	issue := func() (ticket, port string) {
		resp, err := http.Post(srv.URL+api+"/nodes/pve/qemu/100/vncproxy", "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var out struct {
			Data struct{ Port, Ticket string }
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || out.Data.Ticket == "" {
			t.Fatalf("vncproxy = %+v, %v", out, err)
		}
		if p, err := strconv.Atoi(out.Data.Port); err != nil || p < 5900 || p > 5999 {
			t.Fatalf("vncproxy port = %q, want 59xx", out.Data.Port)
		}
		return out.Data.Ticket, out.Data.Port
	}
	token := func(h http.Header) { h.Set("Authorization", "PVEAPIToken=root@pam!test=secret") }
	cookie := func(h http.Header) { h.Set("Cookie", "PVEAuthCookie="+authTicket) }
	open := func(vmid, port, ticket string, auth func(http.Header)) int {
		u := srv.URL + api + "/nodes/pve/qemu/" + vmid + "/vncwebsocket?port=" + port + "&vncticket=" + url.QueryEscape(ticket)
		req, _ := http.NewRequest(http.MethodGet, u, nil)
		if auth != nil {
			auth(req.Header)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}

	ticket, port := issue()
	if got := open("100", port, "PVEVNC:forged", token); got != http.StatusUnauthorized {
		t.Fatalf("forged ticket: %d, want 401", got)
	}
	if got := open("9000", port, ticket, token); got != http.StatusUnauthorized {
		t.Fatalf("another guest's ticket: %d, want 401", got)
	}
	if got := open("100", port, ticket, nil); got != http.StatusUnauthorized {
		t.Fatalf("upgrade without API credentials: %d, want 401", got)
	}
	if got := open("100", port, ticket, func(h http.Header) { h.Set("Cookie", "PVEAuthCookie=forged") }); got != http.StatusUnauthorized {
		t.Fatalf("forged auth cookie: %d, want 401", got)
	}
	other, _ := strconv.Atoi(port)
	if got := open("100", strconv.Itoa(5900+(other-5900+1)%100), ticket, token); got != http.StatusUnauthorized {
		t.Fatalf("a port the proxy was not started on: %d, want 401", got)
	}
	// A plain GET is no websocket, but the ticket is spent all the same.
	if got := open("100", port, ticket, token); got == http.StatusUnauthorized {
		t.Fatal("a fresh ticket was refused")
	}
	if got := open("100", port, ticket, token); got != http.StatusUnauthorized {
		t.Fatalf("reused ticket: %d, want 401", got)
	}
	ticket, port = issue()
	if got := open("100", port, ticket, cookie); got == http.StatusUnauthorized {
		t.Fatal("a session cookie was refused")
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
