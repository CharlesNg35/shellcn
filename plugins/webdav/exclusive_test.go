package webdav

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type directNet struct{}

func (directNet) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, network, addr)
}

func (directNet) HTTP() (string, http.RoundTripper, bool) { return "", nil, false }

// davFiles is a WebDAV server that honours If-None-Match: * on PUT.
type davFiles struct {
	mu    sync.Mutex
	files map[string]string
}

func (d *davFiles) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch r.Method {
	case "PROPFIND":
		w.WriteHeader(http.StatusMultiStatus)
		_, _ = w.Write([]byte(`<?xml version="1.0"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>/</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`))
	case http.MethodPut:
		if _, ok := d.files[r.URL.Path]; ok && r.Header.Get("If-None-Match") == "*" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		body, _ := io.ReadAll(r.Body)
		d.files[r.URL.Path] = string(body)
		w.WriteHeader(http.StatusCreated)
	case http.MethodOptions:
		w.Header().Set("DAV", "1, 2")
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func TestWriteNewNeverCreatesOverAnExistingFile(t *testing.T) {
	dav := &davFiles{files: map[string]string{"/taken.txt": "theirs"}}
	srv := httptest.NewServer(dav)
	defer srv.Close()
	sess, err := (&Plugin{}).Connect(context.Background(), plugin.ConnectConfig{Net: directNet{}, Config: map[string]any{"url": srv.URL + "/", "auth": "none"}})
	if err != nil {
		t.Fatal(err)
	}
	c := sess.(*Session).fs

	err = c.WriteNew(context.Background(), "/taken.txt", strings.NewReader("mine"))
	if !errors.Is(err, os.ErrExist) || dav.files["/taken.txt"] != "theirs" {
		t.Fatalf("err = %v, file = %q", err, dav.files["/taken.txt"])
	}
	if err := c.WriteNew(context.Background(), "/free.txt", strings.NewReader("mine")); err != nil || dav.files["/free.txt"] != "mine" {
		t.Fatalf("a free name should be created: %v", err)
	}
	if err := c.Write(context.Background(), "/taken.txt", strings.NewReader("replaced")); err != nil || dav.files["/taken.txt"] != "replaced" {
		t.Fatalf("a plain write still replaces: %v", err)
	}
}
