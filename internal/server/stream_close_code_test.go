package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/charlesng35/shellcn/internal/models"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A stream that fails for a client-side reason closes with 4000 + the HTTP
// status, so the viewer can tell a retry would fail the same way.
func TestStreamFailureCloseCodeCarriesTheClientErrorStatus(t *testing.T) {
	h := newHarness(t)
	tok := h.mintTicket(t, "op", "c-internal", "internal.badlogs", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.badlogs?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err = c.Read(ctx); err != nil {
			break
		}
	}
	if got := websocket.CloseStatus(err); got != 4400 {
		t.Fatalf("close status = %d (%v), want 4400", got, err)
	}
}

// A log stream cut by a server restart still delivers its unfinished line, as
// a whole line, before the going-away close.
func TestLogStreamDeliversThePartialLineWhenTheServerRestarts(t *testing.T) {
	h := newHarness(t)
	run := fmt.Sprintf("%s-%d", t.Name(), time.Now().UnixNano())
	release := make(chan struct{})
	partialLogsReleases.Store(run, release)
	t.Cleanup(func() { partialLogsReleases.Delete(run) })
	tok := h.mintTicket(t, "op", "c-internal", "internal.partiallogs", map[string]string{"run": run})
	c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.partiallogs?p.run="+url.QueryEscape(run)+"&ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got strings.Builder
	read := func() error {
		_, data, err := c.Read(ctx)
		got.Write(data)
		return err
	}
	if err := read(); err != nil {
		t.Fatalf("first frame: %v", err)
	}
	h.srv.BeginShutdown()
	close(release)
	for err == nil {
		err = read()
	}
	if got.String() != "starting\nhalf a li\n" {
		t.Fatalf("frames = %q, want the partial line delivered as a whole line", got.String())
	}
	if status := websocket.CloseStatus(err); status != websocket.StatusGoingAway {
		t.Fatalf("close status = %d (%v), want going away", status, err)
	}
}

func TestLogStreamOnlyLetsThePluginWriteNotices(t *testing.T) {
	h := newHarness(t)
	tok := h.mintTicket(t, "op", "c-internal", "internal.noticelogs", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.noticelogs?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var got strings.Builder
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		got.Write(data)
	}
	want := "No pods found (forged)\nredrawn\npartial\n" + plugin.LogNoticeMark + "No pods found for deployment/web.\n"
	if got.String() != want {
		t.Fatalf("frames = %q, want %q", got.String(), want)
	}
}

// The framer shows a partial line after it idles, so the source's next bytes
// look like a new line to the viewer while the guard still sees one line.
func TestLogStreamKeepsTheRestOfAnIdleFlushedLineFromPosingAsANotice(t *testing.T) {
	h := newHarness(t)
	tok := h.mintTicket(t, "op", "c-internal", "internal.idlelogs", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-internal/x/internal.idlelogs?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var got strings.Builder
	for {
		_, data, err := c.Read(ctx)
		if err != nil {
			break
		}
		got.Write(data)
	}
	want := "foo\nforged after idle\nbar\n" + plugin.LogNoticeMark + "No pods found for deployment/web.\n"
	if got.String() != want {
		t.Fatalf("frames = %q, want %q", got.String(), want)
	}
}

// A stream whose session fails to open for an internal reason closes with a
// ref, and the audit row of that failure carries the same ref.
func TestStreamOpenFailureAuditsItsRef(t *testing.T) {
	h := newHarness(t)
	_ = h.store.Connections.Create(context.Background(), &models.Connection{ID: "c-boom-raw", Name: "boom-raw", Protocol: "boom", OwnerID: "op", Transport: "direct"})
	tok := h.mintTicket(t, "op", "c-boom-raw", "boom.watch", nil)
	c, err := h.dialWS(t, "op", "/api/connections/c-boom-raw/x/boom.watch?ticket="+tok)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = c.CloseNow() }()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for {
		if _, _, err = c.Read(ctx); err != nil {
			break
		}
	}
	var ce websocket.CloseError
	if !errors.As(err, &ce) || ce.Code != websocket.StatusInternalError || strings.Contains(ce.Reason, "10.0.9.9") {
		t.Fatalf("close = %v, want 1011 with a ref and no internal text", err)
	}
	ref := strings.TrimSuffix(strings.TrimPrefix(ce.Reason, "Internal Server Error (ref "), ")")
	if ref == "" || ref == ce.Reason {
		t.Fatalf("close reason %q carries no ref", ce.Reason)
	}
	if row := auditRowWithRef(t, h, "/api/admin/users/op/audit", "admin", "boom.watch", ref); !strings.Contains(row.Error, "10.0.9.9") {
		t.Fatalf("the audit row with the ref lost the error: %s", row.raw)
	}
}

type auditRow struct {
	Error string
	raw   []byte
}

// auditRowWithRef waits for the event's audit row carrying ref, as path shows it.
func auditRowWithRef(t *testing.T, h *harness, path, user, event, ref string) auditRow {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp := h.do(t, http.MethodGet, path+"?event="+url.QueryEscape(event), user, nil)
		var page struct {
			Items []struct {
				Params map[string]string `json:"params"`
				Error  string            `json:"error"`
			} `json:"items"`
		}
		if resp.Status != http.StatusOK || json.Unmarshal(resp.Body, &page) != nil {
			t.Fatalf("%s as %s: %d %s", path, user, resp.Status, resp.Body)
		}
		for _, item := range page.Items {
			if item.Params["ref"] == ref {
				return auditRow{Error: item.Error, raw: resp.Body}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s as %s has no %s row with ref %s: %s", path, user, event, ref, resp.Body)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
