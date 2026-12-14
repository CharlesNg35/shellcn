package filesystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxCopyIndex bounds the "name (n).ext" candidates tried for one kept copy.
const maxCopyIndex = 99

var doubleExtensions = []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tar.zst"}

// CopyName is the name a kept copy gets: "report (2).pdf", "archive (2).tar.gz",
// ".env (2)". The number goes before the extension so the type survives.
func CopyName(name string, n int) string {
	suffix := " (" + strconv.Itoa(n) + ")"
	lower := strings.ToLower(name)
	dot := strings.LastIndex(name, ".")
	for _, ext := range doubleExtensions {
		if strings.HasSuffix(lower, ext) && len(lower) > len(ext) {
			dot = len(name) - len(ext)
			break
		}
	}
	if dot <= 0 {
		return name + suffix
	}
	return name[:dot] + suffix + name[dot:]
}

// uploadKeepingBoth writes each file under its own name when that is free, or
// under the first free "name (n).ext", in one upload. Each name is checked right
// before its write; a backend with an exclusive create also refuses a name that
// was taken in between, and only that refusal moves on to the next candidate.
func uploadKeepingBoth(ctx context.Context, fs Client, dir string, files []plugin.UploadedFile, names []string) (any, error) {
	used := make([]string, len(files))
	stored := make([]plugin.StoredFile, len(files))
	claimed := map[string]bool{}
	for i, file := range files {
		n := 1
		for {
			name, next, err := freeName(ctx, fs, dir, names[i], n, claimed)
			if err != nil {
				return nil, partial("uploaded", i, len(files), "", false, err)
			}
			claimed[name] = true
			var size int64
			err = writeFresh(joinRemote(dir, name), func(p string, _ bool) error {
				var err error
				size, err = writeUpload(ctx, fs, p, file, true)
				return err
			})
			if err == nil {
				used[i] = name
				stored[i] = plugin.StoredFile{Name: name, Size: size}
				break
			}
			if !errors.Is(err, os.ErrExist) {
				return nil, partial("uploaded", i, len(files), "", false, mapClientError(fs, err))
			}
			n = next
		}
	}
	return withKeepBoth(fs, plugin.UploadResult{OK: true, Files: stored, Names: used}), nil
}

// freeName returns the first candidate from index n on that nothing occupies
// and this upload has not claimed, and the index to resume from.
func freeName(ctx context.Context, fs Client, dir, name string, n int, claimed map[string]bool) (string, int, error) {
	for ; n <= maxCopyIndex; n++ {
		candidate := name
		if n > 1 {
			candidate = CopyName(name, n)
		}
		if claimed[candidate] {
			continue
		}
		info, err := lookup(ctx, fs, joinRemote(dir, candidate))
		if err != nil {
			return "", 0, err
		}
		if info == nil {
			return candidate, n + 1, nil
		}
	}
	return "", 0, fmt.Errorf("%w: %s and its numbered copies up to (%d) already exist in %s", plugin.ErrConflict, name, maxCopyIndex, dir)
}

// withKeepBoth tells the browser when keep both has fallen back to a checked
// create on this connection, so its conflict prompt says it is best-effort.
func withKeepBoth(fs Client, result plugin.UploadResult) plugin.UploadResult {
	if !createsExclusively(fs) {
		result.KeepBoth = plugin.KeepBothChecked
	}
	return result
}

// writeUpload writes one uploaded file to p and returns the bytes written.
func writeUpload(ctx context.Context, fs Client, p string, file plugin.UploadedFile, fresh bool) (int64, error) {
	src, err := file.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = src.Close() }()
	counted := &plugin.CountingReader{Reader: src}
	err = writeTo(ctx, fs, p, counted, fresh)
	return counted.N, err
}
