package filesystem

import (
	"bufio"
	"context"
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"golang.org/x/sync/singleflight"
)

// OwnerNamer is an optional Client capability for backends whose protocol
// reports owners only as numeric ids. The listing shows the number for any id
// it cannot name.
type OwnerNamer interface {
	OwnerNames(ctx context.Context) (users, groups map[int]string)
}

// IDOpener opens an account database through the backend's own file access.
type IDOpener func(ctx context.Context, p string) (io.ReadCloser, error)

const (
	// idFileLimit bounds how much of an account database is read; real ones
	// are far smaller, and a hostile server must not make the gateway buffer
	// much.
	idFileLimit = 4 << 20
	// idLineLimit is the longest line kept; a longer one is skipped whole.
	idLineLimit = 64 << 10
	idRetryBase = 2 * time.Second
	idRetryMax  = 5 * time.Minute
)

// Variables so tests can shorten them.
var (
	// idReadTimeout bounds one read of both files.
	idReadTimeout = 5 * time.Second
	// idWait is how long a listing waits for names before showing ids; the
	// read keeps going and later listings pick the names up.
	idWait = 1500 * time.Millisecond
)

var errIDReadStalled = errors.New("account file read did not finish")

// IDNames caches a server's user and group names for one session. Names are
// read once, outside the lock and bounded by a timeout, so a slow server
// never holds up listings. A missing or forbidden file (a chroot) settles the
// cache; any other failure is retried with backoff.
type IDNames struct {
	flight singleflight.Group

	mu       sync.Mutex
	users    map[int]string
	groups   map[int]string
	settled  bool
	failures int
	retryAt  time.Time
	// reading is set while a read is outstanding, including one abandoned
	// after its timeout: a stalled server never gets a second reader.
	reading bool

	now func() time.Time
}

// Load returns the names known so far, starting a read when none is settled.
// It waits at most idWait (or until ctx ends) for that read.
func (n *IDNames) Load(ctx context.Context, open IDOpener) (users, groups map[int]string) {
	if n.due() {
		ch := n.flight.DoChan("ids", func() (any, error) {
			n.fetch(open)
			return nil, nil
		})
		timer := time.NewTimer(idWait)
		select {
		case <-ch:
		case <-ctx.Done():
		case <-timer.C:
		}
		timer.Stop()
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.users, n.groups
}

func (n *IDNames) clock() time.Time {
	if n.now != nil {
		return n.now()
	}
	return time.Now()
}

func (n *IDNames) due() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	return !n.settled && !n.reading && !n.clock().Before(n.retryAt)
}

type idRead struct {
	users, groups map[int]string
	err           error
}

func (n *IDNames) fetch(open IDOpener) {
	n.mu.Lock()
	if n.reading {
		n.mu.Unlock()
		return
	}
	n.reading = true
	n.mu.Unlock()

	// The read outlives the listing that started it, so it gets its own
	// deadline rather than the request's context.
	ctx, cancel := context.WithTimeout(context.Background(), idReadTimeout)
	done := make(chan idRead, 1)
	plugin.Go("files owner names", func() {
		defer func() {
			n.mu.Lock()
			n.reading = false
			n.mu.Unlock()
		}()
		users, uerr := readIDFile(ctx, open, "/etc/passwd")
		groups, gerr := readIDFile(ctx, open, "/etc/group")
		done <- idRead{users: users, groups: groups, err: errors.Join(uerr, gerr)}
	})

	var res idRead
	select {
	case res = <-done:
	case <-ctx.Done():
		// The goroutine may stay blocked in a read the backend cannot
		// interrupt; reading stays set until it returns.
		res = idRead{err: errIDReadStalled}
	}
	cancel()

	n.mu.Lock()
	defer n.mu.Unlock()
	if res.users != nil {
		n.users = res.users
	}
	if res.groups != nil {
		n.groups = res.groups
	}
	if res.err != nil {
		n.failures++
		n.retryAt = n.clock().Add(retryDelay(n.failures))
		return
	}
	n.settled = true
}

func retryDelay(failures int) time.Duration {
	d := idRetryBase
	for i := 1; i < failures && d < idRetryMax; i++ {
		d *= 2
	}
	return min(d, idRetryMax)
}

// readIDFile returns the names in one account file. A file the server says
// is absent or forbidden is a settled empty answer, not an error.
func readIDFile(ctx context.Context, open IDOpener, p string) (map[int]string, error) {
	rc, err := open(ctx, p)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return map[int]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	names, err := parseIDs(io.LimitReader(rc, idFileLimit))
	if err != nil {
		return nil, err
	}
	return names, nil
}

// ParseIDFile reads name:password:id lines (passwd and group share the
// layout). The first name for an id wins, as getpwuid would return it.
func ParseIDFile(r io.Reader) map[int]string {
	names, _ := parseIDs(r)
	return names
}

func parseIDs(r io.Reader) (map[int]string, error) {
	names := map[int]string{}
	br := bufio.NewReaderSize(r, idLineLimit)
	for {
		line, long, err := br.ReadLine()
		for long && err == nil {
			_, long, err = br.ReadLine()
			line = nil
		}
		if err == io.EOF {
			return names, nil
		}
		if err != nil {
			return names, err
		}
		addIDLine(names, string(line))
	}
}

func addIDLine(names map[int]string, line string) {
	if line == "" || strings.HasPrefix(line, "#") {
		return
	}
	fields := strings.SplitN(line, ":", 4)
	if len(fields) < 3 || fields[0] == "" {
		return
	}
	id, err := strconv.Atoi(fields[2])
	if err != nil || id < 0 {
		return
	}
	if _, seen := names[id]; !seen {
		names[id] = fields[0]
	}
}

func idLabel(names map[int]string, id int) string {
	if name := names[id]; name != "" {
		return name
	}
	return strconv.Itoa(id)
}
