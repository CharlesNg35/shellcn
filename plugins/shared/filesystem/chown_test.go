package filesystem

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func chownFS() *namedFS {
	mem := newMemFS()
	mem.dirs["/etc"] = true
	mem.files["/etc/passwd"] = []byte("tester:x:1000:1000::/:/bin/sh\n")
	mem.files["/etc/group"] = []byte("staff:x:50:\n")
	mem.files["/a.txt"] = []byte("a")
	return &namedFS{ownerFS: &ownerFS{
		modeFS:  &modeFS{memFS: mem, modes: map[string]fs.FileMode{}},
		owners:  map[string][2]int{"/a.txt": {0, 0}},
		canGive: true,
	}}
}

func TestChownTakesNamesOrIDsAndKeepsWhatIsLeftEmpty(t *testing.T) {
	n := chownFS()
	routes := bulkRoutes(t)
	chown := routes["test.files.chown"]

	if _, err := handle(t, chown, n, mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "owner": "tester"})); err != nil {
		t.Fatalf("chown by name: %v", err)
	}
	if got := n.owners["/a.txt"]; got != [2]int{1000, 0} {
		t.Fatalf("owner only: got %v, want [1000 0]", got)
	}
	if _, err := handle(t, chown, n, mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "group": "77"})); err != nil {
		t.Fatalf("chown by id: %v", err)
	}
	if got := n.owners["/a.txt"]; got != [2]int{1000, 77} {
		t.Fatalf("group only: got %v, want [1000 77]", got)
	}
}

func TestChownRejectsUnknownNamesAndEmptyRequests(t *testing.T) {
	chown := bulkRoutes(t)["test.files.chown"]
	for name, body := range map[string]map[string]any{
		"unknown user": {"paths": []string{"/a.txt"}, "owner": "nobody-here"},
		"negative id":  {"paths": []string{"/a.txt"}, "group": "-1"},
		"nothing":      {"paths": []string{"/a.txt"}},
	} {
		n := chownFS()
		if _, err := handle(t, chown, n, mustJSON(t, body)); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%s: err = %v, want invalid input", name, err)
		}
		if got := n.owners["/a.txt"]; got != [2]int{0, 0} {
			t.Fatalf("%s changed the owner to %v", name, got)
		}
	}
}

func TestChownIsUnsupportedWithoutOwners(t *testing.T) {
	c := newCapFS()
	c.files["/a.txt"] = []byte("a")
	_, err := handle(t, bulkRoutes(t)["test.files.chown"], c, mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "owner": "1"}))
	if !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("err = %v, want unsupported", err)
	}
}
