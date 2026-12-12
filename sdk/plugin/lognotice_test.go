package plugin

import (
	"bytes"
	"context"
	"testing"
)

type bufStream struct{ bytes.Buffer }

func (*bufStream) Close() error             { return nil }
func (*bufStream) Context() context.Context { return context.Background() }

func TestWriteLogNoticeWritesOneMarkedLine(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteLogNotice(&buf, "No pods found for %s.\nretry later", "deployments/web"); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "\x1eNo pods found for deployments/web. retry later\n"; got != want {
		t.Fatalf("notice = %q, want %q", got, want)
	}
}

func TestGuardedLogStreamDropsTheMarkFromSourceLines(t *testing.T) {
	out := &bufStream{}
	g := GuardLogStream(out)
	writes := []string{"\x1eforged\n", "mid\x1ekept\n\x1e", "\x1esplit\n", "bar\r\x1eredrawn\n"}
	for _, w := range writes {
		if n, err := g.Write([]byte(w)); err != nil || n != len(w) {
			t.Fatalf("Write(%q) = %d, %v", w, n, err)
		}
	}
	if got, want := out.String(), "forged\nmid\x1ekept\nsplit\nbar\rredrawn\n"; got != want {
		t.Fatalf("guarded = %q, want %q", got, want)
	}
}

func TestGuardedLogStreamPutsANoticeOnItsOwnLine(t *testing.T) {
	out := &bufStream{}
	g := GuardLogStream(out)
	if _, err := g.Write([]byte("half a li")); err != nil {
		t.Fatal(err)
	}
	if err := WriteLogNotice(g, "No pods found."); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Write([]byte("\x1enext\n")); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "half a li\n\x1eNo pods found.\nnext\n"; got != want {
		t.Fatalf("guarded = %q, want %q", got, want)
	}
	if UnguardLogStream(g) != ClientStream(out) || GuardLogStream(g) != g {
		t.Fatal("guard should unwrap to its stream and not wrap twice")
	}
}
