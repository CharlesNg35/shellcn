package webdav

import (
	"errors"
	"io/fs"
	"net/http"
	"testing"

	"github.com/studio-b12/gowebdav"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAFullWebDAVServerReadsAsNoSpace(t *testing.T) {
	err := (&Client{}).MapError(&fs.PathError{Op: "Write", Path: "/a", Err: gowebdav.StatusError{Status: http.StatusInsufficientStorage}})
	if !errors.Is(err, plugin.ErrTooLarge) {
		t.Fatalf("507 → %v", err)
	}
}
