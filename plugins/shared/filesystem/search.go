package filesystem

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A search walks folders breadth first and stops at whichever limit comes
// first; the result says which one so the user can narrow the search.
const (
	SearchMaxResults = 500
	SearchMaxDepth   = 16
	SearchMaxFolders = 5000
	SearchTimeout    = 15 * time.Second
	searchMaxQuery   = 200
	searchPageLimit  = 1000
	defaultDepth     = 8
)

const (
	ReasonResults = "results"
	ReasonFolders = "folders"
	ReasonDepth   = "depth"
	ReasonTime    = "time"
)

// SearchResult is what a file browser search route answers. Scanned counts
// the folders read.
type SearchResult struct {
	Items     []FileEntry `json:"items"`
	Truncated bool        `json:"truncated,omitempty"`
	Reason    string      `json:"reason,omitempty"`
	Scanned   int         `json:"scanned"`
}

// SearchQuery is a validated search request. A term with * or ? is a glob
// over the whole name; any other term matches part of a name. Both ignore
// case.
type SearchQuery struct {
	Term  string
	Depth int
}

// ParseSearch reads the q and depth params of a search route.
func ParseSearch(rc *plugin.RequestContext) (SearchQuery, error) {
	term := strings.TrimSpace(rc.Param("q"))
	if term == "" {
		return SearchQuery{}, fmt.Errorf("%w: enter part of a name to search for", plugin.ErrInvalidInput)
	}
	if utf8.RuneCountInString(term) > searchMaxQuery || strings.ContainsAny(term, "/\x00\n\r") {
		return SearchQuery{}, fmt.Errorf("%w: search for a name of at most %d characters, without slashes", plugin.ErrInvalidInput, searchMaxQuery)
	}
	depth := defaultDepth
	if raw := strings.TrimSpace(rc.Param("depth")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return SearchQuery{}, fmt.Errorf("%w: depth must be a positive number", plugin.ErrInvalidInput)
		}
		depth = min(n, SearchMaxDepth)
	}
	return SearchQuery{Term: term, Depth: depth}, nil
}

// Glob returns the term as a case-insensitive name glob, for backends that
// match on the server side.
func (q SearchQuery) Glob() string {
	if strings.ContainsAny(q.Term, "*?") {
		return q.Term
	}
	return "*" + q.Term + "*"
}

// Matches reports whether a name matches the query.
func (q SearchQuery) Matches(name string) bool {
	name, term := strings.ToLower(name), strings.ToLower(q.Term)
	if strings.ContainsAny(term, "*?") {
		ok, err := path.Match(term, name)
		return err == nil && ok
	}
	return strings.Contains(name, term)
}

type searchDir struct {
	path  string
	depth int
}

func (h handlers) search(rc *plugin.RequestContext) (any, error) {
	fs, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	root, err := resolveRemotePath(rc.Ctx, fs, rc.Param("path"))
	if err != nil {
		return nil, err
	}
	q, err := ParseSearch(rc)
	if err != nil {
		return nil, err
	}
	return Search(rc.Ctx, fs, root, q)
}

// Search walks the folders below root. Links to folders are listed but never
// followed, so a link loop cannot keep it going. A folder it cannot read is
// skipped.
func Search(parent context.Context, fs Client, root string, q SearchQuery) (SearchResult, error) {
	ctx, cancel := context.WithTimeout(parent, SearchTimeout)
	defer cancel()
	result := SearchResult{Items: []FileEntry{}}
	queue := []searchDir{{path: root, depth: 1}}
	for len(queue) > 0 {
		if result.Scanned >= SearchMaxFolders {
			return result.stop(ReasonFolders), nil
		}
		dir := queue[0]
		queue = queue[1:]
		infos, err := readAll(ctx, fs, dir.path)
		if err != nil {
			if parent.Err() != nil {
				return SearchResult{}, parent.Err()
			}
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return result.stop(ReasonTime), nil
			}
			continue
		}
		result.Scanned++
		for _, info := range infos {
			p := joinRemote(dir.path, info.Name())
			if q.Matches(info.Name()) {
				if len(result.Items) >= SearchMaxResults {
					return result.stop(ReasonResults), nil
				}
				result.Items = append(result.Items, searchEntry(ctx, fs, p, info))
			}
			if !info.IsDir() || isLink(info) {
				continue
			}
			if dir.depth >= q.Depth {
				result.Reason = ReasonDepth
				continue
			}
			queue = append(queue, searchDir{path: p, depth: dir.depth + 1})
		}
	}
	if result.Reason != "" {
		result.Truncated = true
	}
	return result, nil
}

func (r SearchResult) stop(reason string) SearchResult {
	r.Truncated, r.Reason = true, reason
	return r
}

func searchEntry(ctx context.Context, fs Client, p string, info os.FileInfo) FileEntry {
	entry := fileEntry(p, info)
	if isLink(info) {
		if target, err := fs.Stat(ctx, p); err == nil && target.IsDir() {
			entry.IsDir = true
		}
	}
	return entry
}

// readAll lists one folder. A paged backend is read page by page, up to the
// same entry cap the browser itself loads.
func readAll(ctx context.Context, fs Client, dir string) ([]os.FileInfo, error) {
	pager, ok := fs.(DirPager)
	if !ok {
		return fs.ReadDir(ctx, dir)
	}
	var out []os.FileInfo
	cursor := ""
	for {
		infos, next, err := pager.ReadDirPage(ctx, dir, cursor, searchPageLimit)
		if err != nil {
			return nil, err
		}
		out = append(out, infos...)
		if next == "" || len(out) >= 20*searchPageLimit {
			return out, nil
		}
		cursor = next
	}
}
