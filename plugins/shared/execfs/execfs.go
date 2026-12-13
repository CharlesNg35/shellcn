// Package execfs implements file browser operations for targets reached only
// through command execution (Docker containers, Kubernetes pods). Every path
// travels as a positional argument, never interpolated into a script, so no
// file name can inject shell.
package execfs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Exec runs argv in the target and returns its stdout.
type Exec func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error)

// Scripts answer with these markers on stdout instead of exit codes, because
// exec transports report failed commands differently.
const (
	markExists   = "SHELLCN:EXISTS"
	markIsDir    = "SHELLCN:ISDIR"
	markNotEmpty = "SHELLCN:NOTEMPTY"
	listDivider  = "SHELLCN:FOLLOW"
	markShort    = "SHELLCN:SHORT"
	markKept     = "SHELLCN:KEPT:"
	markBuffer   = "SHELLCN:BUFFER:"
)

func sh(script string, args ...string) []string {
	return append([]string{"sh", "-c", script, "sh"}, args...)
}

// The script lands the data in a hidden sibling and only then puts it in
// place, so a dropped stream never truncates the file. A replaced regular file
// keeps its mode and owner. The finished copy is written over the original in
// place instead when the owner cannot be given to a new file, or when the
// folder refuses new files (the copy is then buffered in the temp folder). If
// that in-place write fails, the complete copy is kept and named.
const writeScript = `dst=$1
if [ "$4" = follow ] && [ -L "$dst" ]; then dst=$(readlink -f -- "$dst") || exit 1; fi
if [ -d "$dst" ]; then echo ` + markIsDir + `; exit 1; fi
tmp="$(dirname -- "$dst")/.shellcn-$2` + filesystem.TempSuffix + `"
inplace=
trap 'rm -f -- "$tmp"' EXIT
if ! ( umask 077; true > "$tmp" ) 2>/dev/null; then
  if [ -f "$dst" ] && [ ! -L "$dst" ] && ( : >> "$dst" ) 2>/dev/null; then
    buf=${TMPDIR:-/tmp}
    tmp=$(mktemp "$buf/.shellcn-$2.XXXXXX") || { echo ` + markBuffer + `"$buf"; exit 1; }
    inplace=1
  else
    true > "$tmp" || exit 1
  fi
fi
if ! cat > "$tmp"; then
  [ -n "$inplace" ] && echo ` + markBuffer + `"$buf"
  exit 1
fi
if [ "$(wc -c < "$tmp" | tr -d ' ')" != "$3" ]; then echo ` + markShort + `; exit 1; fi
if [ -z "$inplace" ] && [ -f "$dst" ] && [ ! -L "$dst" ]; then
  mode=$(stat -c %a -- "$dst" 2>/dev/null) && chmod "$mode" "$tmp" 2>/dev/null
  own=$(stat -c %u:%g -- "$dst" 2>/dev/null)
  if [ -z "$own" ] || ! chown "$own" "$tmp" 2>/dev/null; then inplace=1; fi
fi
if [ -n "$inplace" ]; then
  exec 3< "$tmp" || exit 1
  if ! cat <&3 > "$dst"; then
    trap - EXIT
    echo ` + markKept + `"$tmp"
    exit 1
  fi
  exit 0
fi
if [ ! -e "$dst" ]; then chmod 644 "$tmp" 2>/dev/null; fi
mv -f -- "$tmp" "$dst" || exit 1`

const cleanupScript = `dst=$1
if [ "$3" = follow ] && [ -L "$dst" ]; then dst=$(readlink -f -- "$dst"); fi
rm -f -- "$(dirname -- "$dst")/.shellcn-$2` + filesystem.TempSuffix + `" "${TMPDIR:-/tmp}/.shellcn-$2".*`

// Write stores size bytes from r at p for an upload: a link at p is replaced
// by the file, never written through.
func Write(ctx context.Context, run Exec, p string, r io.Reader, size int64) error {
	return write(ctx, run, p, r, size, "replace")
}

// Save stores an edited file: a link at p is followed, so the file it points
// to changes and the link stays.
func Save(ctx context.Context, run Exec, p string, r io.Reader, size int64) error {
	return write(ctx, run, p, r, size, "follow")
}

func write(ctx context.Context, run Exec, p string, r io.Reader, size int64, links string) error {
	var b [6]byte
	_, _ = rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	out, err := run(ctx, sh(writeScript, p, id, strconv.FormatInt(size, 10), links), r)
	if ctx.Err() != nil {
		// A cancelled exec kills the shell before its trap runs.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, _ = run(cleanup, sh(cleanupScript, p, id, links), nil)
		return ctx.Err()
	}
	switch {
	case strings.Contains(string(out), markIsDir):
		return fmt.Errorf("%w: %s is a directory", plugin.ErrInvalidInput, path.Base(p))
	case strings.Contains(string(out), markShort):
		return fmt.Errorf("%w: %s was not written completely; the original is unchanged", plugin.ErrUnavailable, path.Base(p))
	}
	if buf := markedLine(out, markBuffer); buf != "" {
		return fmt.Errorf("%w: the new content could not be held in the temporary folder %s (%v); %s is unchanged", plugin.ErrUnavailable, buf, err, path.Base(p)) //nolint:errorlint // the file is unchanged, so this is unavailable whatever the copy failed with
	}
	if kept := markedLine(out, markKept); kept != "" {
		return fmt.Errorf("%w: %s could not be rewritten (%v); the complete new content is kept at %s", plugin.ErrUnavailable, path.Base(p), err, kept) //nolint:errorlint // the content is kept, so this is unavailable whatever the rename failed with
	}
	return err
}

// List reads a directory. The second listing follows links, which tells a
// link to a folder (navigable) from a link to a file.
func List(ctx context.Context, run Exec, dir string) ([]filesystem.FileEntry, error) {
	out, err := run(ctx, sh(`ls -la -- "$1" || exit 1; echo `+listDivider+`; ls -laL -- "$1" 2>/dev/null; true`, dir), nil)
	if err != nil {
		return nil, err
	}
	own, followed, _ := strings.Cut(string(out), listDivider+"\n")
	entries := ParseLs(dir, own)
	targetDirs := map[string]bool{}
	for _, e := range ParseLs(dir, followed) {
		targetDirs[e.Name] = e.IsDir
	}
	for i := range entries {
		if entries[i].Symlink != "" && targetDirs[entries[i].Name] {
			entries[i].IsDir = true
		}
	}
	return entries, nil
}

// ParseLs parses `ls -la` defensively across busybox and coreutils. Names with
// runs of whitespace collapse and times are skipped.
func ParseLs(dir, out string) []filesystem.FileEntry {
	items := make([]filesystem.FileEntry, 0)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" || strings.HasPrefix(line, "total ") {
			continue
		}
		fields := strings.Fields(line)
		// Device files print "major, minor" where the size goes.
		sizeField, nameAt := 4, 8
		if len(fields) > 5 && strings.HasSuffix(fields[4], ",") {
			nameAt = 9
		}
		if len(fields) <= nameAt {
			continue
		}
		name := strings.Join(fields[nameAt:], " ")
		symlink := ""
		if strings.HasPrefix(fields[0], "l") {
			if i := strings.Index(name, " -> "); i >= 0 {
				symlink = name[i+len(" -> "):]
				name = name[:i]
			}
		}
		if name == "." || name == ".." {
			continue
		}
		isDir := strings.HasPrefix(fields[0], "d")
		var size int64
		if nameAt == 8 {
			size, _ = strconv.ParseInt(fields[sizeField], 10, 64)
		}
		entry := filesystem.FileEntry{
			Name:    name,
			Path:    path.Join(dir, name),
			IsDir:   isDir,
			Size:    size,
			Mode:    fields[0],
			Symlink: symlink,
			Owner:   fields[2],
			Group:   fields[3],
		}
		if !isDir {
			entry.MIME = filesystem.MimeFor(entry.Path)
		}
		items = append(items, entry)
	}
	return items
}

// Mkdir creates one folder and refuses to reuse an existing name.
func Mkdir(ctx context.Context, run Exec, p string) error {
	out, err := run(ctx, sh(`if [ -e "$1" ] || [ -L "$1" ]; then echo `+markExists+`; else mkdir -- "$1"; fi`, p), nil)
	if err != nil {
		return err
	}
	if strings.Contains(string(out), markExists) {
		return fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, path.Base(p), path.Dir(p))
	}
	return nil
}

// Rename moves src to dst without replacing anything already there.
func Rename(ctx context.Context, run Exec, src, dst string) error {
	out, err := run(ctx, sh(`if [ -e "$2" ] || [ -L "$2" ]; then echo `+markExists+`; else mv -- "$1" "$2"; fi`, src, dst), nil)
	if err != nil {
		return err
	}
	if strings.Contains(string(out), markExists) {
		return fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, path.Base(dst), path.Dir(dst))
	}
	return nil
}

// DeletePath insists on an explicit path and refuses the root, so an empty or
// shorthand path can never wipe the container.
func DeletePath(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	switch raw {
	case "", ".", "~", "~/":
		return "", fmt.Errorf("%w: choose a file or folder to delete", plugin.ErrInvalidInput)
	}
	p := path.Clean("/" + strings.TrimPrefix(raw, "/"))
	if p == "/" {
		return "", fmt.Errorf("%w: refusing to delete the root directory", plugin.ErrInvalidInput)
	}
	return p, nil
}

// Delete removes a file or link. A folder with content goes only when the user
// confirmed a recursive delete; rm never follows links inside it.
func Delete(ctx context.Context, run Exec, p string, recursive bool) error {
	if path.Clean("/"+p) == "/" {
		return fmt.Errorf("%w: refusing to delete the root directory", plugin.ErrInvalidInput)
	}
	flag := "0"
	if recursive {
		flag = "1"
	}
	script := `if [ -d "$1" ] && [ ! -L "$1" ]; then
  if [ "$2" = 1 ]; then rm -rf -- "$1"
  elif [ -n "$(ls -A -- "$1")" ]; then echo ` + markNotEmpty + `
  else rmdir -- "$1"; fi
else rm -f -- "$1"; fi`
	out, err := run(ctx, sh(script, p, flag), nil)
	if err != nil {
		return err
	}
	if strings.Contains(string(out), markNotEmpty) {
		return fmt.Errorf("%w: %s is not empty; confirm a recursive delete to remove it and everything in it", plugin.ErrConflict, path.Base(p))
	}
	return nil
}

// CheckUpload refuses to replace existing files unless the user agreed, and
// never replaces a folder with a file.
func CheckUpload(ctx context.Context, run Exec, dir string, names []string, overwrite bool) error {
	paths := make([]string, len(names))
	for i, n := range names {
		paths[i] = path.Join(dir, n)
	}
	script := `for f; do
  if [ -d "$f" ] && [ ! -L "$f" ]; then echo "` + markIsDir + ` $f"
  elif [ -e "$f" ] || [ -L "$f" ]; then echo "` + markExists + ` $f"; fi
done`
	out, err := run(ctx, sh(script, paths...), nil)
	if err != nil {
		return err
	}
	var taken []string
	for _, line := range strings.Split(string(out), "\n") {
		if p, ok := strings.CutPrefix(line, markIsDir+" "); ok {
			return fmt.Errorf("%w: a folder named %s already exists in %s", plugin.ErrConflict, path.Base(p), dir)
		}
		if p, ok := strings.CutPrefix(line, markExists+" "); ok {
			taken = append(taken, path.Base(p))
		}
	}
	if len(taken) == 0 || overwrite {
		return nil
	}
	if len(taken) == 1 {
		return fmt.Errorf("%w: %s already exists in %s", plugin.ErrConflict, taken[0], dir)
	}
	return fmt.Errorf("%w: %d files already exist in %s: %s", plugin.ErrConflict, len(taken), dir, strings.Join(taken, ", "))
}

func markedLine(out []byte, mark string) string {
	for _, line := range strings.Split(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, mark); ok {
			return rest
		}
	}
	return ""
}
