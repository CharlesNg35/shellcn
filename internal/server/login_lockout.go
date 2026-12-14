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

// lockoutKeys names the budgets a login spends. Every name has a bucket for
// its folded spelling, so spellings share a budget whether or not the account
// exists and the lockout reveals nothing about existence. A name the store
// resolves also spends the account's bucket, because a database collation may
// match spellings the fold keeps apart. The lookup runs for every name so known
// and unknown names cost the same.
func (s *Server) lockoutKeys(ctx context.Context, username string) []string {
	keys := []string{nameLockoutKey(username)}
	if s.deps.Users != nil {
		if u, err := s.deps.Users.GetByUsername(ctx, username); err == nil {
			keys = append(keys, userLockoutKey(u.ID))
		}
	}
	return keys
}

// accountLockoutKeys are the buckets of a stored account.
func accountLockoutKeys(id, username string) []string {
	return []string{nameLockoutKey(username), userLockoutKey(id)}
}

func userLockoutKey(id string) string { return "id:" + id }

func nameLockoutKey(username string) string { return "name:" + foldUsername(username) }

var usernameFolder = cases.Fold()

// collationLetters are Latin letters MySQL's ai_ci collations equate with a
// base letter that NFKD does not decompose; a middle dot after l is ignored.
var collationLetters = strings.NewReplacer(
	"æ", "ae", "Æ", "AE", "œ", "oe", "Œ", "OE", "ø", "o", "Ø", "O",
	"đ", "d", "Đ", "D", "ð", "d", "Ð", "D", "ł", "l", "Ł", "L",
	"ŀ", "l", "Ŀ", "L", "ħ", "h", "Ħ", "H", "ŧ", "t", "Ŧ", "T",
	"l\u00b7", "l", "L\u00b7", "L",
)

// foldUsername approximates the accent-, width- and case-insensitive
// collations databases use for names.
func foldUsername(username string) string {
	stripped := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, norm.NFKD.String(collationLetters.Replace(norm.NFC.String(username))))
	return strings.TrimSpace(norm.NFKC.String(usernameFolder.String(stripped)))
}

// locked reports whether any of the keys is locked.
func (l *loginLockout) locked(keys ...string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		if st := l.users[key]; st != nil && l.now().Before(st.lockedUntil) {
			return true
		}
	}
	return false
}

// fail records a failed password against every key and returns the longest
// lock it started, zero when it locked none.
func (l *loginLockout) fail(keys ...string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.sweep(now)
	var longest time.Duration
	for _, key := range keys {
		longest = max(longest, l.failKey(key, now))
	}
	return longest
}

func (l *loginLockout) failKey(key string, now time.Time) time.Duration {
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

func (l *loginLockout) clear(keys ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, key := range keys {
		delete(l.users, key)
	}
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
