package filesystem

import (
	"context"
	"fmt"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// countingLinks counts the link targets a listing reads.
type countingLinks struct {
	*linkFS
	reads int
}

func (c *countingLinks) ReadLink(ctx context.Context, p string) (string, error) {
	c.reads++
	return c.linkFS.ReadLink(ctx, p)
}

func TestAListingPageReadsTheTargetsOfItsOwnLinksOnly(t *testing.T) {
	l := &countingLinks{linkFS: newLinkFS()}
	l.dirs["/d"] = true
	l.dirs["/elsewhere"] = true
	for i := range 300 {
		l.files[fmt.Sprintf("/d/f%03d", i)] = nil
		l.links[fmt.Sprintf("/d/l%03d", i)] = "/elsewhere"
	}
	infos, err := l.ReadDir(context.Background(), "/d")
	if err != nil {
		t.Fatal(err)
	}

	page := listWindow(context.Background(), l, "/d", infos, plugin.PageRequest{Limit: 50})

	if l.reads != 50 {
		t.Fatalf("read %d link targets for a page of 50", l.reads)
	}
	if *page.Total != 600 || page.NextCursor == "" {
		t.Fatalf("total %d, next %q", *page.Total, page.NextCursor)
	}
	first := page.Items[0]
	if first.Name != "l000" || !first.IsDir || first.Symlink != "/elsewhere" {
		t.Fatalf("a link to a folder sorts and opens as one: %+v", first)
	}
}

func TestListingPagesTogetherHoldTheWholeFolderInOrder(t *testing.T) {
	l := newLinkFS()
	l.dirs["/d"] = true
	l.dirs["/d/B"] = true
	l.files["/d/a.txt"] = nil
	l.files["/d/C.txt"] = nil
	l.links["/d/alink"] = "/d/B"
	l.links["/d/zlink"] = "/d/a.txt"
	infos, err := l.ReadDir(context.Background(), "/d")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	req := plugin.PageRequest{Limit: 2}
	for {
		page := listWindow(context.Background(), l, "/d", infos, req)
		for _, e := range page.Items {
			names = append(names, e.Name)
		}
		if page.NextCursor == "" {
			break
		}
		req.Cursor = page.NextCursor
	}
	if got := fmt.Sprint(names); got != "[alink B a.txt C.txt zlink]" {
		t.Fatalf("pages = %s", got)
	}
}
