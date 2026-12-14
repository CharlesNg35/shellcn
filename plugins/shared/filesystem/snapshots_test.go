package filesystem

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// keptFS reads a folder through memFS, counting full reads, and keeps its
// listings in a Snapshots as a session-long client does.
type keptFS struct {
	*memFS
	Snapshots
	reads int
}

func (k *keptFS) ReadDir(ctx context.Context, p string) ([]os.FileInfo, error) {
	k.reads++
	return k.memFS.ReadDir(ctx, p)
}

func keptFolder(n int) *keptFS {
	k := &keptFS{memFS: newMemFS()}
	k.dirs["/d"] = true
	for i := range n {
		k.files[fmt.Sprintf("/d/f%04d", i)] = nil
	}
	return k
}

func pageThrough(t *testing.T, fs Client, req plugin.PageRequest) []string {
	t.Helper()
	var names []string
	for {
		page, err := listFolder(context.Background(), fs, "/d", req)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range page.Items {
			names = append(names, e.Name)
		}
		if page.NextCursor == "" {
			return names
		}
		req.Cursor = page.NextCursor
	}
}

func TestPagesAfterTheFirstReadTheFolderOnce(t *testing.T) {
	k := keptFolder(1200)
	names := pageThrough(t, k, plugin.PageRequest{Limit: 500})
	if len(names) != 1200 || k.reads != 1 {
		t.Fatalf("%d names over %d reads", len(names), k.reads)
	}
}

func TestPagesOfASnapshotNeitherRepeatNorSkipWhenTheFolderChanges(t *testing.T) {
	k := keptFolder(10)
	first, err := listFolder(context.Background(), k, "/d", plugin.PageRequest{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	k.files["/d/a-new"] = nil
	names := pageThrough(t, k, plugin.PageRequest{Limit: 4, Cursor: first.NextCursor})
	if fmt.Sprint(names) != "[f0004 f0005 f0006 f0007 f0008 f0009]" {
		t.Fatalf("later pages = %v", names)
	}
}

func TestAnExpiredSnapshotReadsTheFolderAgain(t *testing.T) {
	now := time.Now()
	snapshotNow = func() time.Time { return now }
	t.Cleanup(func() { snapshotNow = time.Now })
	k := keptFolder(10)
	first, _ := listFolder(context.Background(), k, "/d", plugin.PageRequest{Limit: 4})
	now = now.Add(snapshotTTL + time.Second)

	page, err := listFolder(context.Background(), k, "/d", plugin.PageRequest{Limit: 4, Cursor: first.NextCursor})
	if err != nil || k.reads != 2 || page.Items[0].Name != "f0004" {
		t.Fatalf("reads %d, page %v, err %v", k.reads, page.Items, err)
	}
}

func TestASnapshotIsNeverServedForAnotherFolder(t *testing.T) {
	k := keptFolder(10)
	k.dirs["/e"] = true
	k.files["/e/only"] = nil
	first, _ := listFolder(context.Background(), k, "/d", plugin.PageRequest{Limit: 4})
	page, err := listFolder(context.Background(), k, "/e", plugin.PageRequest{Limit: 4, Cursor: first.NextCursor})
	if err != nil || len(page.Items) != 1 || page.Items[0].Name != "only" {
		t.Fatalf("page %v, err %v", page.Items, err)
	}
}

func TestSnapshotsStayWithinTheirBound(t *testing.T) {
	var s Snapshots
	big := make([]listedInfo, snapshotEntries/2+1)
	a := s.keep("/a", big)
	b := s.keep("/b", big)
	if _, ok := s.get(a, "/a"); ok {
		t.Fatal("an older snapshot past the bound was kept")
	}
	if _, ok := s.get(b, "/b"); !ok {
		t.Fatal("the newest snapshot was dropped")
	}
	c := s.keep("/b", big[:1])
	if _, ok := s.get(b, "/b"); ok {
		t.Fatal("a folder read again kept its older snapshot")
	}
	if _, ok := s.get(c, "/b"); !ok {
		t.Fatal("the new snapshot is missing")
	}
}

func TestAPlainOffsetCursorStillPages(t *testing.T) {
	m := newMemFS()
	m.dirs["/d"] = true
	for i := range 10 {
		m.files[fmt.Sprintf("/d/f%04d", i)] = nil
	}
	names := pageThrough(t, m, plugin.PageRequest{Limit: 4})
	if len(names) != 10 {
		t.Fatalf("%d names", len(names))
	}
}
