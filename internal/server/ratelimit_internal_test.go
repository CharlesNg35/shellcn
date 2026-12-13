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
