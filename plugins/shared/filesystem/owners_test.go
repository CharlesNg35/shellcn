package filesystem

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestParseIDFileKeepsTheFirstNameForEachID(t *testing.T) {
	names := ParseIDFile(strings.NewReader(strings.Join([]string{
		"# comment",
		"root:x:0:0:root:/root:/bin/sh",
		"tester:x:1000:1000::/home/tester:/bin/sh",
		"alias:x:1000:1000::/home/alias:/bin/sh",
		"broken-line",
		"neg:x:-1:0::/:/bin/sh",
		":x:5:5::/:/bin/sh",
		"",
	}, "\n")))
	want := map[int]string{0: "root", 1000: "tester"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for id, name := range want {
		if names[id] != name {
			t.Fatalf("names[%d] = %q, want %q", id, names[id], name)
		}
	}
}

// namedFS is a backend that reports numeric owners and can read its account
// files, like an SFTP server.
type namedFS struct {
	*ownerFS
	names IDNames
	reads atomic.Int32
}

func (n *namedFS) Filesystem() (Client, error) { return n, nil }

func (n *namedFS) OwnerNames(ctx context.Context) (map[int]string, map[int]string) {
	return n.names.Load(ctx, func(ctx context.Context, p string) (io.ReadCloser, error) {
		n.reads.Add(1)
		return n.Open(ctx, p)
	})
}

func TestListingNamesOwnersAndFallsBackToTheID(t *testing.T) {
	mem := newMemFS()
	mem.dirs["/etc"] = true
	mem.files["/etc/passwd"] = []byte("tester:x:1000:1000::/home/tester:/bin/sh\n")
	mem.files["/etc/group"] = []byte("staff:x:50:\n")
	mem.files["/a.txt"] = []byte("a")
	mem.files["/b.txt"] = []byte("b")
	n := &namedFS{ownerFS: &ownerFS{
		modeFS: &modeFS{memFS: mem, modes: map[string]fs.FileMode{}},
		owners: map[string][2]int{"/a.txt": {1000, 50}, "/b.txt": {4242, 4343}},
	}}

	ctx := context.Background()
	for range 2 {
		infos, err := n.ReadDir(ctx, "/")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][2]string{}
		for _, e := range dirEntries(ctx, n, "/", infos) {
			if !e.IsDir {
				got[e.Name] = [2]string{e.Owner, e.Group}
			}
		}
		if got["a.txt"] != [2]string{"tester", "staff"} {
			t.Fatalf("a.txt owner = %v", got["a.txt"])
		}
		if got["b.txt"] != [2]string{"4242", "4343"} {
			t.Fatalf("b.txt owner = %v", got["b.txt"])
		}
	}
	if got := n.reads.Load(); got != 2 {
		t.Fatalf("account files read %d times, want once each (2)", got)
	}
}

func TestUnreadableAccountFilesLeaveNumbers(t *testing.T) {
	var names IDNames
	users, groups := names.Load(context.Background(), func(context.Context, string) (io.ReadCloser, error) {
		return nil, fs.ErrPermission
	})
	if idLabel(users, 1000) != "1000" || idLabel(groups, 50) != "50" {
		t.Fatalf("labels = %q, %q", idLabel(users, 1000), idLabel(groups, 50))
	}
}

func TestALongLineIsSkippedNotTheRestOfTheFile(t *testing.T) {
	long := "huge:x:7:7:" + strings.Repeat("g", 70<<10) + ":/:/bin/sh"
	names := ParseIDFile(strings.NewReader("root:x:0:0::/root:/bin/sh\n" + long + "\nlate:x:1001:1001::/:/bin/sh\n"))
	if names[0] != "root" || names[1001] != "late" {
		t.Fatalf("names = %v", names)
	}
	if _, ok := names[7]; ok {
		t.Fatalf("over-long line was kept")
	}
}

// fakeClock lets a test step past retry backoff without sleeping.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func passwdOpener(opens *atomic.Int32, fail func(n int32) error) IDOpener {
	return func(_ context.Context, p string) (io.ReadCloser, error) {
		n := opens.Add(1)
		if err := fail(n); err != nil {
			return nil, err
		}
		if p == "/etc/passwd" {
			return io.NopCloser(strings.NewReader("tester:x:1000:1000::/:/bin/sh\n")), nil
		}
		return io.NopCloser(strings.NewReader("staff:x:50:\n")), nil
	}
}

func TestATransientFailureIsRetriedAfterBackoff(t *testing.T) {
	clock := &fakeClock{t: time.Unix(0, 0)}
	names := IDNames{now: clock.now}
	var opens atomic.Int32
	open := passwdOpener(&opens, func(n int32) error {
		if n == 1 {
			return errors.New("connection reset")
		}
		return nil
	})
	ctx := context.Background()

	users, _ := names.Load(ctx, open)
	if idLabel(users, 1000) != "1000" {
		t.Fatalf("first load named %q", idLabel(users, 1000))
	}
	before := opens.Load()
	users, _ = names.Load(ctx, open)
	if opens.Load() != before || idLabel(users, 1000) != "1000" {
		t.Fatalf("retried inside the backoff window")
	}

	clock.advance(idRetryBase)
	users, groups := names.Load(ctx, open)
	if users[1000] != "tester" || groups[50] != "staff" {
		t.Fatalf("after backoff users=%v groups=%v", users, groups)
	}
	settled := opens.Load()
	clock.advance(idRetryMax)
	names.Load(ctx, open)
	if opens.Load() != settled {
		t.Fatalf("a settled cache read the files again")
	}
}

func TestMissingAccountFilesSettleWithoutRetrying(t *testing.T) {
	clock := &fakeClock{t: time.Unix(0, 0)}
	names := IDNames{now: clock.now}
	var opens atomic.Int32
	open := passwdOpener(&opens, func(int32) error { return fs.ErrNotExist })
	names.Load(context.Background(), open)
	clock.advance(idRetryMax)
	names.Load(context.Background(), open)
	if got := opens.Load(); got != 2 {
		t.Fatalf("opens = %d, want 2 (one attempt per file, no retry)", got)
	}
}

func TestAStalledReadNeverBlocksListings(t *testing.T) {
	defer func(w, r time.Duration) { idWait, idReadTimeout = w, r }(idWait, idReadTimeout)
	idWait, idReadTimeout = 50*time.Millisecond, 150*time.Millisecond

	release := make(chan struct{})
	defer close(release)
	var opens atomic.Int32
	open := func(context.Context, string) (io.ReadCloser, error) {
		opens.Add(1)
		<-release // a server that never answers
		return nil, errors.New("too late")
	}
	clock := &fakeClock{t: time.Unix(0, 0)}
	names := IDNames{now: clock.now}

	var wg sync.WaitGroup
	start := time.Now()
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			users, _ := names.Load(context.Background(), open)
			if idLabel(users, 1000) != "1000" {
				t.Errorf("named an id while the read is stalled")
			}
		}()
	}
	wg.Wait()
	if waited := time.Since(start); waited > time.Second {
		t.Fatalf("listings waited %v on a stalled read", waited)
	}

	time.Sleep(idReadTimeout + 50*time.Millisecond)
	clock.advance(idRetryMax)
	names.Load(context.Background(), open)
	if got := opens.Load(); got != 1 {
		t.Fatalf("opens = %d, want 1: a stalled reader must not get company", got)
	}
}
