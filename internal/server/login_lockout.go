package server

import (
	"strings"
	"sync"
	"time"
)

const (
	lockoutWindow    = 15 * time.Minute
	lockoutThreshold = 10
	lockoutBase      = 30 * time.Second
	lockoutMax       = lockoutWindow
	lockoutSweepAt   = 10000
)

// loginLockout limits failed password logins per username, whatever address
// they claim to come from. Unknown names are tracked like real ones, so the
// answer never tells which accounts exist. Each lockout doubles the next one
// until a quiet window passes.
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

func lockoutKey(username string) string {
	return strings.ToLower(strings.TrimSpace(username))
}

// locked reports whether username may not try a password right now.
func (l *loginLockout) locked(username string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	st := l.users[lockoutKey(username)]
	return st != nil && l.now().Before(st.lockedUntil)
}

// fail records a failed password and returns how long the account is now
// locked for, zero when this failure did not lock it.
func (l *loginLockout) fail(username string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	key := lockoutKey(username)
	st := l.users[key]
	if st == nil {
		st = &lockState{}
		l.users[key] = st
	}
	if now.Sub(st.last) > lockoutWindow && !now.Before(st.lockedUntil) {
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

func (l *loginLockout) clear(username string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.users, lockoutKey(username))
}

// sweep drops quiet entries once the map is large, so a spray of made-up
// usernames cannot grow it without bound.
func (l *loginLockout) sweep(now time.Time) {
	if len(l.users) < lockoutSweepAt {
		return
	}
	for k, st := range l.users {
		if now.Sub(st.last) > lockoutWindow && !now.Before(st.lockedUntil) {
			delete(l.users, k)
		}
	}
}
