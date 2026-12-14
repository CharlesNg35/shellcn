package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestCopyNameKeepsTheExtension(t *testing.T) {
	for name, want := range map[string]string{
		"report.pdf":     "report (2).pdf",
		"archive.tar.gz": "archive (2).tar.gz",
		".env":           ".env (2)",
		"Makefile":       "Makefile (2)",
		"a.b.c":          "a.b (2).c",
		".tar.gz":        ".tar (2).gz",
	} {
		if got := CopyName(name, 2); got != want {
			t.Errorf("CopyName(%q) = %q, want %q", name, got, want)
		}
	}
}

func keptNames(t *testing.T, res any) []string {
	t.Helper()
	r, ok := res.(plugin.UploadResult)
	if !ok || !r.OK || len(r.Files) != len(r.Names) {
		t.Fatalf("result = %#v", res)
	}
	for i, f := range r.Files {
		if f.Name != r.Names[i] {
			t.Fatalf("files %v disagree with names %q", r.Files, r.Names)
		}
	}
	return r.Names
}

func TestKeepBothWritesEachFileOnceUnderTheFirstFreeName(t *testing.T) {
	fs := newMemFS()
	fs.dirs["/d"] = true
	fs.files["/d/report.txt"] = []byte("old")
	fs.files["/d/report (2).txt"] = []byte("old 2")
	files := []plugin.UploadedFile{
		makeUpload(t, "report.txt", []byte("a")),
		makeUpload(t, "report.txt", []byte("b")),
		makeUpload(t, "new.txt", []byte("c")),
	}
	res, err := uploadKeepingBoth(context.Background(), fs, "/d", files, []string{"report.txt", "report.txt", "new.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if got := keptNames(t, res); !slices.Equal(got, []string{"report (3).txt", "report (4).txt", "new.txt"}) {
		t.Fatalf("names = %q", got)
	}
	if string(fs.files["/d/report.txt"]) != "old" || string(fs.files["/d/report (2).txt"]) != "old 2" {
		t.Fatal("keep both must not touch the existing files")
	}
	if string(fs.files["/d/report (3).txt"]) != "a" || string(fs.files["/d/report (4).txt"]) != "b" {
		t.Fatalf("copies = %q %q", fs.files["/d/report (3).txt"], fs.files["/d/report (4).txt"])
	}
}

// racingFS is an exclusive-create backend where other writers get in between
// the name check and the create.
type racingFS struct {
	*memFS
	writeNew func(p string) error
	attempts []string
}

func (r *racingFS) WriteNew(ctx context.Context, p string, src io.Reader) error {
	r.attempts = append(r.attempts, p)
	if err := r.writeNew(p); err != nil {
		return err
	}
	return r.Write(ctx, p, src)
}

func TestKeepBothMovesOnOnlyWhenTheExclusiveCreateFindsTheNameTaken(t *testing.T) {
	fs := &racingFS{memFS: newMemFS()}
	fs.dirs["/d"] = true
	fs.files["/d/a.txt"] = []byte("old")
	fs.writeNew = func(p string) error {
		if p == "/d/a (2).txt" {
			fs.files[p] = []byte("someone else")
			return fmt.Errorf("create %s: %w", p, os.ErrExist)
		}
		return nil
	}
	res, err := uploadKeepingBoth(context.Background(), fs, "/d", []plugin.UploadedFile{makeUpload(t, "a.txt", []byte("mine"))}, []string{"a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if got := keptNames(t, res); !slices.Equal(got, []string{"a (3).txt"}) {
		t.Fatalf("names = %q", got)
	}
	if string(fs.files["/d/a (2).txt"]) != "someone else" || string(fs.files["/d/a (3).txt"]) != "mine" {
		t.Fatal("the racing writer's file must survive")
	}

	locked := errors.New("423 locked")
	fs = &racingFS{memFS: newMemFS(), writeNew: func(string) error { return fmt.Errorf("%w: %w", plugin.ErrConflict, locked) }}
	fs.dirs["/d"] = true
	fs.files["/d/a.txt"] = []byte("old")
	_, err = uploadKeepingBoth(context.Background(), fs, "/d", []plugin.UploadedFile{makeUpload(t, "a.txt", []byte("mine"))}, []string{"a.txt"})
	if !errors.Is(err, locked) {
		t.Fatalf("err = %v", err)
	}
	if len(fs.attempts) != 1 {
		t.Fatalf("a conflict other than an existing name must not be retried: %q", fs.attempts)
	}
}

func TestKeepBothGivesUpPastTheLastCopyNumber(t *testing.T) {
	fs := newMemFS()
	fs.dirs["/d"] = true
	fs.files["/d/a"] = nil
	for n := 2; n <= maxCopyIndex; n++ {
		fs.files["/d/"+CopyName("a", n)] = nil
	}
	_, err := uploadKeepingBoth(context.Background(), fs, "/d", []plugin.UploadedFile{makeUpload(t, "a", []byte("x"))}, []string{"a"})
	if !errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("err = %v", err)
	}
}

// fallbackFS rejects its first exclusive create the way an endpoint without
// conditional writes does, then creates with a check.
type fallbackFS struct {
	racingFS
	checked bool
}

func (f *fallbackFS) WriteNew(ctx context.Context, p string, src io.Reader) error {
	if !f.checked {
		f.checked = true
		f.attempts = append(f.attempts, p)
		_, _ = io.ReadAll(src)
		return fmt.Errorf("create %s: %w", p, ErrCreateNotExclusive)
	}
	return f.racingFS.WriteNew(ctx, p, src)
}

func (f *fallbackFS) CreatesExclusively() bool { return !f.checked }

func TestKeepBothRetriesOnceWhenTheServerCannotCreateExclusively(t *testing.T) {
	fs := &fallbackFS{racingFS: racingFS{memFS: newMemFS(), writeNew: func(string) error { return nil }}}
	fs.dirs["/d"] = true
	fs.files["/d/a.txt"] = []byte("old")
	res, err := uploadKeepingBoth(context.Background(), fs, "/d", []plugin.UploadedFile{makeUpload(t, "a.txt", []byte("mine"))}, []string{"a.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(fs.attempts, []string{"/d/a (2).txt", "/d/a (2).txt"}) || string(fs.files["/d/a (2).txt"]) != "mine" {
		t.Fatalf("attempts = %q, copy = %q", fs.attempts, fs.files["/d/a (2).txt"])
	}
	if got := res.(plugin.UploadResult).Files; !slices.Equal(got, []plugin.StoredFile{{Name: "a (2).txt", Size: 4}}) {
		t.Fatalf("the retried write is what was stored, got %v", got)
	}
	if mode := res.(plugin.UploadResult).KeepBoth; mode != plugin.KeepBothChecked {
		t.Fatalf("the browser must learn keep both is checked now, got %v", mode)
	}
}
