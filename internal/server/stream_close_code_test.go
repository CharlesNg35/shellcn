package server_test

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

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
