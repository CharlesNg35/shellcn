package filesystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func searchFS() *memFS {
	m := newMemFS()
	for _, d := range []string{"/srv", "/srv/app", "/srv/app/config", "/srv/app/config/deep", "/srv/logs"} {
		m.dirs[d] = true
	}
	for _, f := range []string{"/srv/app/Config.yaml", "/srv/app/config/app.conf", "/srv/app/config/deep/config.bak", "/srv/logs/app.log", "/srv/readme.md"} {
		m.files[f] = []byte("x")
	}
	return m
}

func searchPaths(r SearchResult) []string {
	out := make([]string, 0, len(r.Items))
	for _, e := range r.Items {
		out = append(out, e.Path)
	}
	sort.Strings(out)
	return out
}

func callSearch(t *testing.T, m *memFS, params map[string]string) (SearchResult, error) {
	t.Helper()
	h := handlers{resolve: fsSession}
	out, err := h.search(plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, m, params, nil, nil))
	if err != nil {
		return SearchResult{}, err
	}
	return out.(SearchResult), nil
}

func TestSearchFindsNamesInSubfoldersIgnoringCase(t *testing.T) {
	r, err := callSearch(t, searchFS(), map[string]string{"path": "/srv", "q": "CONFIG"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	want := []string{"/srv/app/Config.yaml", "/srv/app/config", "/srv/app/config/deep/config.bak"}
	if got := searchPaths(r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("matches = %v, want %v", got, want)
	}
	if r.Truncated || r.Scanned != 5 {
		t.Fatalf("truncated=%v scanned=%d, want a full walk of 5 folders", r.Truncated, r.Scanned)
	}
}

func TestSearchGlobMatchesWholeNames(t *testing.T) {
	r, err := callSearch(t, searchFS(), map[string]string{"path": "/srv", "q": "*.conf"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if got := searchPaths(r); fmt.Sprint(got) != "[/srv/app/config/app.conf]" {
		t.Fatalf("glob matches = %v", got)
	}
}

func TestSearchStopsAtTheDepthLimitAndSaysSo(t *testing.T) {
	r, err := callSearch(t, searchFS(), map[string]string{"path": "/srv", "q": "config", "depth": "2"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if got := searchPaths(r); fmt.Sprint(got) != "[/srv/app/Config.yaml /srv/app/config]" {
		t.Fatalf("depth-limited matches = %v", got)
	}
	if !r.Truncated || r.Reason != ReasonDepth {
		t.Fatalf("truncated=%v reason=%q, want the depth limit named", r.Truncated, r.Reason)
	}
}

func TestSearchCapsResults(t *testing.T) {
	m := newMemFS()
	for i := range SearchMaxResults + 50 {
		m.files[fmt.Sprintf("/f%04d.txt", i)] = []byte("x")
	}
	r, err := callSearch(t, m, map[string]string{"path": "/", "q": ".txt"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(r.Items) != SearchMaxResults || !r.Truncated || r.Reason != ReasonResults {
		t.Fatalf("%d results, truncated=%v reason=%q", len(r.Items), r.Truncated, r.Reason)
	}
}

func TestSearchRejectsUnsafeOrEmptyTerms(t *testing.T) {
	for _, q := range []string{"", "  ", "a/b", "x\x00y"} {
		if _, err := callSearch(t, searchFS(), map[string]string{"path": "/", "q": q}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("q=%q: err = %v, want invalid input", q, err)
		}
	}
}

func TestSearchEndsWhenTheCallerLeaves(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Search(ctx, cancelFS{searchFS()}, "/srv", SearchQuery{Term: "x", Depth: 4})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// cancelFS fails a listing once its context is done, like a network backend.
type cancelFS struct{ *memFS }

func (c cancelFS) ReadDir(ctx context.Context, p string) ([]os.FileInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return c.memFS.ReadDir(ctx, p)
}
