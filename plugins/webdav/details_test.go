package webdav

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/studio-b12/gowebdav"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const propfindReply = `<?xml version="1.0" encoding="utf-8"?>
<D:multistatus xmlns:D="DAV:"><D:response><D:href>/a.txt</D:href><D:propstat><D:prop>
<D:displayname>a.txt</D:displayname><D:getcontentlength>5</D:getcontentlength>
<D:getcontenttype>text/plain</D:getcontenttype><D:getetag>"e-1"</D:getetag>
<D:getlastmodified>Mon, 02 Jan 2026 03:04:05 GMT</D:getlastmodified><D:resourcetype/>
</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`

func TestDetailsShowTheETagAndContentType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(propfindReply))
	}))
	defer srv.Close()
	c := &Client{client: gowebdav.NewClient(srv.URL, "", "")}
	sections, err := c.Details(context.Background(), "/a.txt")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range sections[0].Rows {
		got[r.Label] = r.Value
	}
	if got["ETag"] != "e-1" || got["Content type"] != "text/plain" {
		t.Fatalf("rows = %v", got)
	}
}

func TestALockedResourceIsAConflictThatSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusLocked)
	}))
	defer srv.Close()
	c := &Client{client: gowebdav.NewClient(srv.URL, "", "")}
	err := c.MapError(c.Write(context.Background(), "/a.txt", strings.NewReader("x")))
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("a 423 = %v, want a conflict naming the lock", err)
	}
}
