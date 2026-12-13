package session_test

import (
	"context"
	"testing"

	"github.com/charlesng35/shellcn/internal/session"
)

func TestAttachmentLivesAsLongAsTheSession(t *testing.T) {
	m := session.New(session.Options{})
	defer m.Shutdown()
	key := session.Key{ConnectionID: "c1", ActorScope: "u1"}
	acquire := func() *session.Handle {
		h, err := m.Acquire(context.Background(), key, "u1", connector(&fakeSession{}, nil))
		if err != nil {
			t.Fatalf("acquire: %v", err)
		}
		return h
	}
	type slot struct{ n int }
	h := acquire()
	first := h.Attachment("k", func() any { return &slot{n: 1} }).(*slot)
	if again := acquire().Attachment("k", func() any { return &slot{n: 2} }).(*slot); again != first {
		t.Fatalf("a second handle on the same session got a different value: %+v", again)
	}

	m.Close(key)
	if after := acquire().Attachment("k", func() any { return &slot{n: 3} }).(*slot); after == first || after.n != 3 {
		t.Fatalf("a new session reused the closed session's value: %+v", after)
	}
}
