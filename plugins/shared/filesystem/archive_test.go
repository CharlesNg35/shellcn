package filesystem

import (
	"errors"
	"io"
	"os"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func withArchiveLimits(t *testing.T, entries int, bytes int64) {
	t.Helper()
	prevEntries, prevBytes := archiveMaxEntries, archiveMaxBytes
	archiveMaxEntries, archiveMaxBytes = entries, bytes
	t.Cleanup(func() { archiveMaxEntries, archiveMaxBytes = prevEntries, prevBytes })
}

func TestArchiveRejectsAnOversizedSelectionBeforeStreaming(t *testing.T) {
	withArchiveLimits(t, 100, 8)
	m := newMemFS()
	m.files["/big.bin"] = []byte("0123456789")

	out, err := handle(t, bulkRoutes(t)["test.files.archive"], m, mustJSON(t, map[string]any{"paths": []string{"/big.bin"}}))
	if !errors.Is(err, plugin.ErrTooLarge) {
		t.Fatalf("want ErrTooLarge before any byte is sent, got %T, %v", out, err)
	}
}

func TestArchiveRejectsTooManyEntriesBeforeStreaming(t *testing.T) {
	withArchiveLimits(t, 2, 1<<20)
	m := newMemFS()
	m.dirs["/d"] = true
	for _, n := range []string{"a", "b", "c"} {
		m.files["/d/"+n] = []byte(n)
	}

	_, err := handle(t, bulkRoutes(t)["test.files.archive"], m, mustJSON(t, map[string]any{"paths": []string{"/d"}}))
	if !errors.Is(err, plugin.ErrTooLarge) {
		t.Fatalf("want ErrTooLarge, got %v", err)
	}
}

func TestArchiveStreamFailsWhenAFileCannotBeRead(t *testing.T) {
	m := newMemFS()
	m.files["/a.txt"] = []byte("alpha")
	m.files["/b.txt"] = []byte("beta")
	m.openErr = map[string]error{"/b.txt": os.ErrPermission}

	out, err := handle(t, bulkRoutes(t)["test.files.archive"], m, mustJSON(t, map[string]any{"paths": []string{"/a.txt", "/b.txt"}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadAll(out.(*plugin.Download).Body); err == nil {
		t.Fatal("a file that vanished mid-archive must fail the stream, not end it cleanly")
	}
}
