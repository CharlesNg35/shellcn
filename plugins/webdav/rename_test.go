package webdav

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/studio-b12/gowebdav"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestRenameNeverOverwritesButReplaceDoes(t *testing.T) {
	var overwrite []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		overwrite = append(overwrite, r.Header.Get("Overwrite"))
		if r.Header.Get("Overwrite") == "F" {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := &Client{client: gowebdav.NewClient(srv.URL, "", "")}
	ctx := context.Background()

	err := filesystem.Client(c).Rename(ctx, "/a", "/A")
	for _, h := range overwrite {
		if h != "F" {
			t.Fatalf("rename sent Overwrite: %q", h)
		}
	}
	overwrite = nil
	if mapped := c.MapError(err); !errors.Is(mapped, plugin.ErrConflict) {
		t.Fatalf("rename onto an existing entry: err = %v, mapped = %v", err, mapped)
	}
	if err := c.Replace(ctx, "/tmp", "/A"); err != nil {
		t.Fatal(err)
	}
	if len(overwrite) != 1 || overwrite[0] != "T" {
		t.Fatalf("replace sent Overwrite: %v, want [T]", overwrite)
	}
}
