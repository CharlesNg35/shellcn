package execfs

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

func TestSearchFindsMatchesWithoutFollowingLinks(t *testing.T) {
	root := tree(t)
	r, err := Search(context.Background(), localSh(t), root, filesystem.SearchQuery{Term: "F.TXT", Depth: 8})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	var got []string
	for _, e := range r.Items {
		got = append(got, strings.TrimPrefix(e.Path, root))
	}
	sort.Strings(got)
	if strings.Join(got, ",") != "/dir/sub/f.txt" {
		t.Fatalf("matches = %v", got)
	}
	r, err = Search(context.Background(), localSh(t), root, filesystem.SearchQuery{Term: "sub", Depth: 8})
	if err != nil || len(r.Items) != 1 || !r.Items[0].IsDir {
		t.Fatalf("folder match = %#v, %v", r.Items, err)
	}
	r, _ = Search(context.Background(), localSh(t), root, filesystem.SearchQuery{Term: "precious", Depth: 8})
	if len(r.Items) != 1 || strings.Contains(r.Items[0].Path, "to-dir") || strings.Contains(r.Items[0].Path, "link") {
		t.Fatalf("a match through a link was listed: %#v", r.Items)
	}
}

func TestSearchPassesHostileNamesAsArguments(t *testing.T) {
	root := t.TempDir()
	evil := `$(touch pwned)'"; touch pwned2 #`
	if err := os.WriteFile(filepath.Join(root, "x"+evil), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Search(context.Background(), localSh(t), root, filesystem.SearchQuery{Term: evil, Depth: 2})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(r.Items) != 1 || r.Items[0].Name != "x"+evil {
		t.Fatalf("hostile name not matched literally: %#v", r.Items)
	}
	for _, f := range []string{"pwned", "pwned2"} {
		if _, err := os.Stat(filepath.Join(root, f)); err == nil {
			t.Fatal("the search term ran as shell")
		}
	}
}

func TestSearchCutsAtTheResultLimit(t *testing.T) {
	root := t.TempDir()
	for i := range filesystem.SearchMaxResults + 5 {
		_ = os.WriteFile(filepath.Join(root, fmt.Sprintf("m%04d", i)), nil, 0o644)
	}
	r, err := Search(context.Background(), localSh(t), root, filesystem.SearchQuery{Term: "m", Depth: 1})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(r.Items) != filesystem.SearchMaxResults || !r.Truncated || r.Reason != filesystem.ReasonResults {
		t.Fatalf("%d items, truncated=%v reason=%q", len(r.Items), r.Truncated, r.Reason)
	}
}
