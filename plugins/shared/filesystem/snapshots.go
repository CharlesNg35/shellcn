package filesystem

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A folder read in full to sort it is kept for the pages after the first, so
// "Load more" through a large folder reads it once rather than once a page,
// and its pages neither repeat nor skip entries when the folder changes. The
// first page always reads the folder afresh.
const (
	snapshotTTL = 2 * time.Minute
	// snapshotEntries bounds what one connection holds across its snapshots.
	snapshotEntries = 200_000
)

var snapshotNow = time.Now

// Snapshots holds a connection's folder listings for paging. A Client that
// lives as long as its session embeds one (or returns its session's) to opt in.
type Snapshots struct {
	mu   sync.Mutex
	next uint64
	held []listingSnapshot
}

// ListingSnapshots makes an embedded Snapshots satisfy Snapshotter.
func (s *Snapshots) ListingSnapshots() *Snapshots { return s }

// Snapshotter is an optional Client capability: the store its listings are
// kept in between pages.
type Snapshotter interface {
	ListingSnapshots() *Snapshots
}

type listingSnapshot struct {
	id      uint64
	dir     string
	at      time.Time
	ordered []listedInfo
}

func (s *Snapshots) keep(dir string, ordered []listedInfo) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	held := []listingSnapshot{{id: s.next, dir: dir, at: snapshotNow(), ordered: ordered}}
	total := len(ordered)
	for _, old := range s.held {
		if old.dir == dir || snapshotNow().Sub(old.at) > snapshotTTL || total+len(old.ordered) > snapshotEntries {
			continue
		}
		held = append(held, old)
		total += len(old.ordered)
	}
	s.held = held
	return s.next
}

func (s *Snapshots) get(id uint64, dir string) ([]listedInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, snap := range s.held {
		if snap.id == id && snap.dir == dir && snapshotNow().Sub(snap.at) <= snapshotTTL {
			return snap.ordered, true
		}
	}
	return nil, false
}

// listFolder pages a folder that has no cursor-native listing: a cursor that
// names a kept snapshot pages through it, anything else reads the folder.
func listFolder(ctx context.Context, fs Client, dir string, req plugin.PageRequest) (FilePage, error) {
	snaps := snapshotsOf(fs)
	id, offset := parseCursor(req.Cursor)
	ordered, ok := []listedInfo(nil), false
	if snaps != nil && id != 0 {
		ordered, ok = snaps.get(id, dir)
	}
	if !ok {
		infos, err := fs.ReadDir(ctx, dir)
		if err != nil {
			return FilePage{}, err
		}
		ordered, id = orderInfos(ctx, fs, dir, infos), 0
		if snaps != nil && len(ordered) > pageLimit(req.Limit) {
			id = snaps.keep(dir, ordered)
		}
	}
	return window(ctx, fs, dir, ordered, id, offset, req), nil
}

func snapshotsOf(fs Client) *Snapshots {
	if s, ok := fs.(Snapshotter); ok {
		return s.ListingSnapshots()
	}
	return nil
}

func window(ctx context.Context, fs Client, dir string, ordered []listedInfo, id uint64, offset int, req plugin.PageRequest) FilePage {
	total := len(ordered)
	if offset < 0 || offset > total {
		offset = 0
	}
	end := min(offset+pageLimit(req.Limit), total)
	next := ""
	if end < total {
		next = encodeCursor(id, end)
	}
	return FilePage{Items: entriesOf(ctx, fs, dir, ordered[offset:end]), NextCursor: next, Total: &total, Path: dir, Truncated: next != ""}
}

// A cursor is the offset of the next entry, after the snapshot it pages when
// there is one: "12.500".
func encodeCursor(id uint64, offset int) string {
	text := strconv.Itoa(offset)
	if id != 0 {
		text = strconv.FormatUint(id, 10) + "." + text
	}
	return base64.RawURLEncoding.EncodeToString([]byte(text))
}

func parseCursor(cursor string) (uint64, int) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if cursor == "" || err != nil {
		return 0, 0
	}
	idText, offsetText, paged := strings.Cut(string(raw), ".")
	if !paged {
		idText, offsetText = "", idText
	}
	offset, err := strconv.Atoi(offsetText)
	if err != nil {
		return 0, 0
	}
	id, _ := strconv.ParseUint(idText, 10, 64)
	return id, offset
}
