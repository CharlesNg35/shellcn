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

func TestARefusedUploadIsAPermissionError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && strings.Contains(r.URL.Path, ".shellcn-"):
			w.WriteHeader(http.StatusForbidden)
		case r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusCreated)
		}
	}))
	defer srv.Close()
	c := &Client{client: gowebdav.NewClient(srv.URL, "", "")}
	ctx := context.Background()

	err := c.Write(ctx, "/locked/.app.conf.shellcn-tmp", strings.NewReader("x"))
	if !errors.Is(c.MapError(err), plugin.ErrForbidden) {
		t.Fatalf("a 403 upload = %v, mapped %v; want forbidden so a save can fall back to writing in place", err, c.MapError(err))
	}
	_, err = c.Open(ctx, "/gone.txt")
	if !errors.Is(c.MapError(err), plugin.ErrNotFound) {
		t.Fatalf("a missing file = %v, want not found", c.MapError(err))
	}
}
