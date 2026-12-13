package execfs

import (
	"context"
	"errors"
	"path"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

// searchScript prints "d PATH" or "f PATH" for each match, one more than the
// limit so a cut is visible. The pattern, folder and limits are positional
// arguments; pseudo filesystems are pruned because walking them never ends
// well. Links are listed but never followed.
const searchScript = `find "$1" -mindepth 1 -maxdepth "$2" \( -path /proc -o -path /sys -o -path /dev \) -prune -o -iname "$3" -print 2>/dev/null |
head -n "$4" |
while IFS= read -r f; do
  if [ -d "$f" ]; then echo "d $f"; else echo "f $f"; fi
done`

// Search finds names matching q below dir with find, bounded by the query's
// depth, the shared result cap and the shared time limit.
func Search(parent context.Context, run Exec, dir string, q filesystem.SearchQuery) (filesystem.SearchResult, error) {
	ctx, cancel := context.WithTimeout(parent, filesystem.SearchTimeout)
	defer cancel()
	limit := filesystem.SearchMaxResults + 1
	out, err := run(ctx, sh(searchScript, dir, strconv.Itoa(q.Depth), q.Glob(), strconv.Itoa(limit)), nil)
	result := filesystem.SearchResult{Items: parseSearch(string(out))}
	if err != nil {
		if parent.Err() != nil {
			return filesystem.SearchResult{}, parent.Err()
		}
		if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return filesystem.SearchResult{}, err
		}
		result.Truncated, result.Reason = true, filesystem.ReasonTime
	}
	if len(result.Items) > filesystem.SearchMaxResults {
		result.Items = result.Items[:filesystem.SearchMaxResults]
		result.Truncated, result.Reason = true, filesystem.ReasonResults
	}
	return result, nil
}

func parseSearch(out string) []filesystem.FileEntry {
	items := []filesystem.FileEntry{}
	for _, line := range strings.Split(out, "\n") {
		kind, p, ok := strings.Cut(line, " ")
		if !ok || (kind != "d" && kind != "f") || !strings.HasPrefix(p, "/") {
			continue
		}
		entry := filesystem.FileEntry{Name: path.Base(p), Path: p, IsDir: kind == "d"}
		if !entry.IsDir {
			entry.MIME = filesystem.MimeFor(p)
		}
		items = append(items, entry)
	}
	return items
}
