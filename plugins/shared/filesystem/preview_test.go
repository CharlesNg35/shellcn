package filesystem

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func fileRoutes() map[string]plugin.Route {
	routes := map[string]plugin.Route{}
	for _, r := range Routes("test", "test") {
		routes[r.ID] = r
	}
	return routes
}

func callRoute(route plugin.Route, sess plugin.Session, params map[string]string, body []byte) (any, error) {
	return route.Handle(plugin.NewRequestContext(context.Background(), plugin.User{}, sess, params, nil, body))
}

func TestReadTruncatesOnRuneBoundary(t *testing.T) {
	fs := newMemFS()
	// "é" is two bytes; an odd prefix length puts the cut inside a rune.
	data := append([]byte("x"), bytes.Repeat([]byte("é"), InlineEditLimit)...)
	fs.files["/big.txt"] = data

	out, err := callRoute(fileRoutes()["test.files.read"], fs, map[string]string{"path": "/big.txt"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	content := out.(FileContent)
	if content.Encoding != "utf8" {
		t.Fatalf("a multibyte text file cut mid-rune must still preview as text, got encoding %q", content.Encoding)
	}
	if !content.Truncated || !utf8.ValidString(content.Content) {
		t.Fatalf("truncated=%v valid=%v", content.Truncated, utf8.ValidString(content.Content))
	}
	if content.Size != int64(len(data)) {
		t.Fatalf("size = %d, want the full file size %d", content.Size, len(data))
	}
}

func TestWriteRefusesToOverwriteFilesBeyondTheInlineLimit(t *testing.T) {
	fs := newMemFS()
	original := bytes.Repeat([]byte("a"), InlineEditLimit+10)
	fs.files["/big.log"] = original

	_, err := callRoute(fileRoutes()["test.files.write"], fs, map[string]string{"path": "/big.log"}, mustJSON(t, map[string]any{"content": "partial"}))
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("write over a file larger than the inline limit: err = %v, want ErrConflict", err)
	}
	if !strings.Contains(err.Error(), "too large to edit") {
		t.Fatalf("error should tell the user why: %v", err)
	}
	if !bytes.Equal(fs.files["/big.log"], original) {
		t.Fatal("the original file must be left untouched")
	}
}

func TestWriteAllowsSmallAndNewFiles(t *testing.T) {
	fs := newMemFS()
	fs.files["/small.txt"] = []byte("old")
	routes := fileRoutes()
	for _, p := range []string{"/small.txt", "/new.txt"} {
		if _, err := callRoute(routes["test.files.write"], fs, map[string]string{"path": p}, mustJSON(t, map[string]any{"content": "fresh"})); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
		if string(fs.files[p]) != "fresh" {
			t.Fatalf("%s = %q", p, fs.files[p])
		}
	}
}
