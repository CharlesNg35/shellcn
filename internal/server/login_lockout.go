package server

import (
	"context"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const (
	lockoutWindow    = 15 * time.Minute
	lockoutThreshold = 10
	lockoutBase      = 30 * time.Second
	lockoutMax       = lockoutWindow
	lockoutSweepAt   = 10000
)

// loginLockout limits failed password logins per account, whatever address
// they claim to come from. Unknown names are tracked like real ones, so the
// answer never tells which accounts exist. Each lockout doubles the next one
// until the account has been quiet for a window after its last lock.
type loginLockout struct {
	mu    sync.Mutex
	now   func() time.Time
	users map[string]*lockState
}

type lockState struct {
	failures    []time.Time
	strikes     int
	lockedUntil time.Time
	last        time.Time
}

func newLoginLockout(now func() time.Time) *loginLockout {
	return &loginLockout{now: now, users: map[string]*lockState{}}
}

// lockoutKey names the account a login is for. A name the store resolves is
// keyed by the user id, because a database collation may match many spellings
// (accents, full-width letters) to one account. The lookup runs for every name
// so known and unknown names cost the same.
func (s *Server) lockoutKey(ctx context.Context, username string) string {
	if s.deps.Users != nil {
		if u, err := s.deps.Users.GetByUsername(ctx, username); err == nil {
			return userLockoutKey(u.ID)
		}
	}
	return "name:" + foldUsername(username)
}

func userLockoutKey(id string) string { return "id:" + id }

var usernameFolder = cases.Fold()

func foldUsername(username string) string {
	folded := usernameFolder.String(norm.NFKC.String(username))
	folded = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, folded)
	return strings.TrimSpace(folded)
}

func (l *loginLockout) locked(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.users[key]
	return st != nil && l.now().Before(st.lockedUntil)
}

// fail records a failed password and returns how long the account is now
// locked for, zero when this failure did not lock it.
func (l *loginLockout) fail(key string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	st := l.users[key]
	if st == nil {
		st = &lockState{}
		l.users[key] = st
	}
	if now.Sub(st.quietSince()) > lockoutWindow {
		st.strikes = 0
	}
	st.last = now
	recent := st.failures[:0]
	for _, at := range st.failures {
		if now.Sub(at) < lockoutWindow {
			recent = append(recent, at)
		}
	}
	st.failures = append(recent, now)
	if len(st.failures) < lockoutThreshold {
		return 0
	}
	st.failures = st.failures[:0]
	st.strikes++
	d := min(lockoutBase<<(st.strikes-1), lockoutMax)
	st.lockedUntil = now.Add(d)
	return d
}

// quietSince is when the account last saw a failure or came out of a lock.
func (st *lockState) quietSince() time.Time {
	if st.lockedUntil.After(st.last) {
		return st.lockedUntil
	}
	return st.last
}

func (l *loginLockout) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.users, key)
}

// sweep drops quiet entries once the map is large, so a spray of made-up
// usernames cannot grow it without bound.
func (l *loginLockout) sweep(now time.Time) {
	if len(l.users) < lockoutSweepAt {
		return
	}
	for k, st := range l.users {
		if now.Sub(st.quietSince()) > lockoutWindow {
			delete(l.users, k)
		}
	}
}
