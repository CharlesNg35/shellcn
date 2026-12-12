// Package execfs implements file browser operations for targets reached only
// through command execution (Docker containers, Kubernetes pods). Every path
// travels as a positional argument, never interpolated into a script, so no
// file name can inject shell.
package execfs

import (
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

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
)

func sh(script string, args ...string) []string {
	return append([]string{"sh", "-c", script, "sh"}, args...)
}

// Write stores size bytes from r at p. The data lands in a hidden sibling
// first and replaces p only once all of it arrived, so a dropped stream never
// truncates the file and a link at p is replaced rather than written through.
// A replaced regular file keeps its permissions.
func Write(ctx context.Context, run Exec, p string, r io.Reader, size int64) error {
	script := `tmp=$2
if cat > "$tmp" && [ "$(wc -c < "$tmp" | tr -d ' ')" = "$3" ]; then
  if [ -f "$1" ] && [ ! -L "$1" ]; then
    mode=$(stat -c %a -- "$1" 2>/dev/null) && chmod "$mode" "$tmp" 2>/dev/null
  fi
  mv -f -- "$tmp" "$1" && exit 0
fi
rm -f -- "$tmp"
echo ` + markShort + `
exit 1`
	out, err := run(ctx, sh(script, p, filesystem.TempSibling(p, filesystem.TempSuffix), strconv.FormatInt(size, 10)), r)
	if strings.Contains(string(out), markShort) {
		return fmt.Errorf("%w: %s was not written completely; the original is unchanged", plugin.ErrUnavailable, path.Base(p))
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
