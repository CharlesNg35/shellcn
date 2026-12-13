package filesystem

import (
	"context"
	"io"
	"io/fs"
	"strings"
	"testing"
)

func TestParseIDFileKeepsTheFirstNameForEachID(t *testing.T) {
	names := ParseIDFile(strings.NewReader(strings.Join([]string{
		"# comment",
		"root:x:0:0:root:/root:/bin/sh",
		"tester:x:1000:1000::/home/tester:/bin/sh",
		"alias:x:1000:1000::/home/alias:/bin/sh",
		"broken-line",
		"neg:x:-1:0::/:/bin/sh",
		":x:5:5::/:/bin/sh",
		"",
	}, "\n")))
	want := map[int]string{0: "root", 1000: "tester"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for id, name := range want {
		if names[id] != name {
			t.Fatalf("names[%d] = %q, want %q", id, names[id], name)
		}
	}
}

// namedFS is a backend that reports numeric owners and can read its account
// files, like an SFTP server.
type namedFS struct {
	*ownerFS
	names IDNames
	reads int
}

func (n *namedFS) OwnerNames(ctx context.Context) (map[int]string, map[int]string) {
	return n.names.Load(ctx, func(ctx context.Context, p string) (io.ReadCloser, error) {
		n.reads++
		return n.Open(ctx, p)
	})
}

func TestListingNamesOwnersAndFallsBackToTheID(t *testing.T) {
	mem := newMemFS()
	mem.dirs["/etc"] = true
	mem.files["/etc/passwd"] = []byte("tester:x:1000:1000::/home/tester:/bin/sh\n")
	mem.files["/etc/group"] = []byte("staff:x:50:\n")
	mem.files["/a.txt"] = []byte("a")
	mem.files["/b.txt"] = []byte("b")
	n := &namedFS{ownerFS: &ownerFS{
		modeFS: &modeFS{memFS: mem, modes: map[string]fs.FileMode{}},
		owners: map[string][2]int{"/a.txt": {1000, 50}, "/b.txt": {4242, 4343}},
	}}

	ctx := context.Background()
	for range 2 {
		infos, err := n.ReadDir(ctx, "/")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][2]string{}
		for _, e := range dirEntries(ctx, n, "/", infos) {
			if !e.IsDir {
				got[e.Name] = [2]string{e.Owner, e.Group}
			}
		}
		if got["a.txt"] != [2]string{"tester", "staff"} {
			t.Fatalf("a.txt owner = %v", got["a.txt"])
		}
		if got["b.txt"] != [2]string{"4242", "4343"} {
			t.Fatalf("b.txt owner = %v", got["b.txt"])
		}
	}
	if n.reads != 2 {
		t.Fatalf("account files read %d times, want once each (2)", n.reads)
	}
}

func TestUnreadableAccountFilesLeaveNumbers(t *testing.T) {
	var names IDNames
	users, groups := names.Load(context.Background(), func(context.Context, string) (io.ReadCloser, error) {
		return nil, fs.ErrPermission
	})
	if idLabel(users, 1000) != "1000" || idLabel(groups, 50) != "50" {
		t.Fatalf("labels = %q, %q", idLabel(users, 1000), idLabel(groups, 50))
	}
}
