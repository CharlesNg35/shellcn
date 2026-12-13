package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"strings"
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
		"unknown user":                   {"paths": []string{"/a.txt"}, "owner": "nobody-here"},
		"negative id":                    {"paths": []string{"/a.txt"}, "group": "-1"},
		"uid past 32 bits wraps to root": {"paths": []string{"/a.txt"}, "owner": "4294967296"},
		"uid -1 means unchanged":         {"paths": []string{"/a.txt"}, "owner": "4294967295"},
		"nothing":                        {"paths": []string{"/a.txt"}},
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

func TestChownTakesTheLargestUsableID(t *testing.T) {
	n := chownFS()
	_, err := handle(t, bulkRoutes(t)["test.files.chown"], n, mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "owner": "4294967294"}))
	if err != nil {
		t.Fatalf("chown: %v", err)
	}
	if got := n.owners["/a.txt"]; got != [2]int{4294967294, 0} {
		t.Fatalf("got %v, want [4294967294 0]", got)
	}
}

func TestChownAuditsWhatChangedAndWhatWasThere(t *testing.T) {
	n := chownFS()
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, n, nil, nil,
		mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "owner": "tester", "group": "staff"}))
	if _, err := bulkRoutes(t)["test.files.chown"].Handle(rc); err != nil {
		t.Fatalf("chown: %v", err)
	}
	want := map[string]string{
		"paths": "/a.txt", "owner": "tester", "group": "staff",
		"uid": "1000", "gid": "50", "previous": "/a.txt=0:0",
	}
	for k, v := range want {
		if got := rc.AuditDetails()[k]; got != v {
			t.Errorf("audit %s = %q, want %q", k, got, v)
		}
	}
}

func TestChmodAuditsTheNewAndPreviousModes(t *testing.T) {
	n := chownFS()
	n.modes["/a.txt"] = 0o640 | fs.ModeSetgid
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, n, nil, nil,
		mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "mode": "0600"}))
	if _, err := bulkRoutes(t)["test.files.chmod"].Handle(rc); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if got := rc.AuditDetails(); got["mode"] != "0600" || got["previous"] != "/a.txt=2640" || got["paths"] != "/a.txt" {
		t.Fatalf("audit detail = %v", got)
	}
}

func TestAuditListKeepsLargeSelectionsShort(t *testing.T) {
	items := make([]string, plugin.AuditListItems+3)
	for i := range items {
		items[i] = "/f"
	}
	if got := plugin.AuditList(items); !strings.HasSuffix(got, "… and 3 more") || strings.Count(got, "/f") != plugin.AuditListItems {
		t.Fatalf("AuditList = %q", got)
	}
}

func TestARefusedChownStillAuditsItsTargets(t *testing.T) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, chownFS(), nil, nil,
		mustJSON(t, map[string]any{"paths": []string{"/a.txt"}, "owner": "4294967296"}))
	if _, err := bulkRoutes(t)["test.files.chown"].Handle(rc); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("err = %v, want invalid input", err)
	}
	if got := rc.AuditDetails(); got["paths"] != "/a.txt" || got["owner"] != "4294967296" {
		t.Fatalf("audit detail = %v, want the paths and the owner asked for", got)
	}
}
