package server

import (
	"testing"
	"time"
)

func TestLoginLockoutBacksOffPerUsername(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := newLoginLockout(func() time.Time { return now })
	failN := func(n int) time.Duration {
		var d time.Duration
		for range n {
			d = l.fail("Alice ")
			now = now.Add(time.Second)
		}
		return d
	}
	if d := failN(9); d != 0 || l.locked("alice") {
		t.Fatalf("9 failures must not lock: %v", d)
	}
	if d := failN(1); d != 30*time.Second || !l.locked("ALICE") {
		t.Fatalf("the 10th failure locks for 30s, case-insensitively: %v", d)
	}
	if l.locked("bob") {
		t.Fatal("one account's lockout must not touch another")
	}
	now = now.Add(30 * time.Second)
	if l.locked("alice") {
		t.Fatal("the lockout must run out")
	}
	if d := failN(10); d != time.Minute {
		t.Fatalf("the next lockout doubles: %v", d)
	}
	l.clear("alice")
	if l.locked("alice") {
		t.Fatal("an admin unlock must lift the lockout")
	}

	now = now.Add(time.Hour)
	if d := failN(10); d != 30*time.Second {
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
