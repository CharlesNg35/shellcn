package filesystem

import (
	"bufio"
	"context"
	"io"
	"strconv"
	"strings"
	"sync"
)

// OwnerNamer is an optional Client capability for backends whose protocol
// reports owners only as numeric ids. The listing shows the number for any id
// it cannot name.
type OwnerNamer interface {
	OwnerNames(ctx context.Context) (users, groups map[int]string)
}

// idFileLimit bounds how much of an account database is read; real ones are
// far smaller, and a hostile server must not make the gateway buffer much.
const idFileLimit = 4 << 20

// IDNames caches a server's user and group names for one session, read once
// from passwd- and group-format files through the backend's own file access.
type IDNames struct {
	mu     sync.Mutex
	loaded bool
	users  map[int]string
	groups map[int]string
}

// Load returns the cached names, reading them on first use. An unreadable
// file (a chroot, a locked-down server) leaves that side empty.
func (n *IDNames) Load(ctx context.Context, open func(ctx context.Context, p string) (io.ReadCloser, error)) (users, groups map[int]string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.loaded {
		n.users = readIDFile(ctx, open, "/etc/passwd")
		n.groups = readIDFile(ctx, open, "/etc/group")
		n.loaded = true
	}
	return n.users, n.groups
}

func readIDFile(ctx context.Context, open func(ctx context.Context, p string) (io.ReadCloser, error), p string) map[int]string {
	rc, err := open(ctx, p)
	if err != nil {
		return map[int]string{}
	}
	defer func() { _ = rc.Close() }()
	return ParseIDFile(io.LimitReader(rc, idFileLimit))
}

// ParseIDFile reads name:password:id lines (passwd and group share the
// layout). The first name for an id wins, as getpwuid would return it.
func ParseIDFile(r io.Reader) map[int]string {
	names := map[int]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 64<<10)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.SplitN(line, ":", 4)
		if len(fields) < 3 || fields[0] == "" {
			continue
		}
		id, err := strconv.Atoi(fields[2])
		if err != nil || id < 0 {
			continue
		}
		if _, seen := names[id]; !seen {
			names[id] = fields[0]
		}
	}
	return names
}

func idLabel(names map[int]string, id int) string {
	if name := names[id]; name != "" {
		return name
	}
	return strconv.Itoa(id)
}
