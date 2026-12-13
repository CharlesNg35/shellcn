package server

import (
	"testing"
	"time"
)

func TestLoginLockoutBacksOffPerAccount(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newLoginLockout(func() time.Time { return now })
	failN := func(key string, n int) time.Duration {
		var d time.Duration
		for range n {
			d = l.fail(key)
			now = now.Add(time.Second)
		}
		return d
	}
	if d := failN("alice", 9); d != 0 || l.locked("alice") {
		t.Fatalf("9 failures must not lock: %v", d)
	}
	if d := failN("alice", 1); d != 30*time.Second || !l.locked("alice") {
		t.Fatalf("the 10th failure locks for 30s: %v", d)
	}
	if l.locked("bob") {
		t.Fatal("one account's lockout must not touch another")
	}
	now = now.Add(30 * time.Second)
	if l.locked("alice") {
		t.Fatal("the lockout must run out")
	}
	if d := failN("alice", 10); d != time.Minute {
		t.Fatalf("the next lockout doubles: %v", d)
	}
	l.clear("alice")
	if l.locked("alice") {
		t.Fatal("an admin unlock must lift the lockout")
	}

	now = now.Add(time.Hour)
	if d := failN("alice", 10); d != 30*time.Second {
		t.Fatalf("after a quiet window the backoff starts over: %v", d)
	}

	now = now.Add(time.Hour)
	for range 9 {
		l.fail("carol")
		now = now.Add(2 * time.Minute)
	}
	if l.fail("carol"); l.locked("carol") {
		t.Fatal("failures older than the window must not count")
	}
}

func TestLoginLockoutStaysAtTheCapWhenGuessingResumesAfterALock(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newLoginLockout(func() time.Time { return now })
	var got []time.Duration
	for range 8 {
		var d time.Duration
		for d == 0 {
			d = l.fail("admin")
		}
		got = append(got, d)
		now = now.Add(d + time.Minute)
	}
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("lockouts = %v, want %v", got, want)
		}
	}
}

func TestFoldUsernameMatchesWidthCaseAndInvisibleVariants(t *testing.T) {
	for _, in := range []string{"admin", " Admin ", "ＡＤＭＩＮ", "ad\u200dmin", "AD\u00admin", "ádmin", "ÀDMÏN", "ādmīn"} {
		if got := foldUsername(in); got != "admin" {
			t.Errorf("foldUsername(%q) = %q", in, got)
		}
	}
}

// MySQL's utf8mb4_0900_ai_ci matches these pairs, so they must share a budget
// or a lock on one spelling tells whether the other is a real account.
func TestFoldUsernameMatchesMySQLCollationPairs(t *testing.T) {
	pairs := [][2]string{
		{"ađmin", "admin"},
		{"ÐAVE", "dave"},
		{"æsir", "aesir"},
		{"Œuvre", "oeuvre"},
		{"bjørn", "bjorn"},
		{"Øyvind", "oyvind"},
		{"łukasz", "lukasz"},
		{"Ŀuis", "luis"},
		{"pal\u00b7la", "palla"},
		{"ħana", "hana"},
		{"ŧom", "tom"},
		{"straße", "strasse"},
	}
	for _, p := range pairs {
		if a, b := foldUsername(p[0]), foldUsername(p[1]); a != b {
			t.Errorf("foldUsername(%q) = %q, foldUsername(%q) = %q; want equal", p[0], a, p[1], b)
		}
	}
	for _, p := range [][2]string{{"þor", "thor"}, {"ıx", "ix"}} {
		if foldUsername(p[0]) == foldUsername(p[1]) {
			t.Errorf("%q and %q are distinct in MySQL too and must stay apart", p[0], p[1])
		}
	}
}
