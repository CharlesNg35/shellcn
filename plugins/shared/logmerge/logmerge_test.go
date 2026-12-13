package logmerge

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestCopyTruncatesAnOverlongLineAndContinues(t *testing.T) {
	long := strings.Repeat("x", MaxLineBytes+300*1024)
	src := strings.NewReader("first\n" + long + "\nafter\nno newline at end")
	var out strings.Builder
	if err := Copy(context.Background(), NewWriter(&out), src, Prefix("app")); err != nil {
		t.Fatalf("copy: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4", len(lines))
	}
	if lines[0] != "[app] first" || lines[2] != "[app] after" || lines[3] != "[app] no newline at end" {
		t.Fatalf("unexpected lines %q / %q / %q", lines[0], lines[2], lines[3])
	}
	if want := "[app] " + strings.Repeat("x", MaxLineBytes) + " … [truncated 307200 bytes]"; lines[1] != want {
		t.Fatalf("long line has %d bytes, suffix %q", len(lines[1]), lines[1][len(lines[1])-40:])
	}
}

type failAfter struct {
	r   io.Reader
	err error
}

func (f *failAfter) Read(p []byte) (int, error) {
	n, err := f.r.Read(p)
	if errors.Is(err, io.EOF) {
		return n, f.err
	}
	return n, err
}

func TestCopyDeliversThePartialLineWhenTheStreamBreaks(t *testing.T) {
	src := &failAfter{r: strings.NewReader("whole\nhalf a li"), err: io.ErrUnexpectedEOF}
	var out strings.Builder
	err := Copy(context.Background(), NewWriter(&out), src, Prefix("app"))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("err = %v, want the read error", err)
	}
	if got, want := out.String(), "[app] whole\n[app] half a li\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
}

func TestConcurrentSourcesKeepWholeLines(t *testing.T) {
	var buf strings.Builder
	w := NewWriter(&buf)
	long := strings.Repeat("x", 200_000)
	var wg sync.WaitGroup
	for _, src := range []string{"web", "db"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := strings.NewReader(strings.Repeat("hello\n"+long+"\n", 20) + "tail")
			_ = Copy(context.Background(), w, r, Prefix(src))
		}()
	}
	wg.Wait()
	lines := strings.Split(strings.TrimSuffix(buf.String(), "\n"), "\n")
	if len(lines) != 2*41 {
		t.Fatalf("%d lines, want %d", len(lines), 2*41)
	}
	for _, line := range lines {
		ok := strings.HasPrefix(line, "[web] ") || strings.HasPrefix(line, "[db] ")
		body := line[strings.Index(line, "] ")+2:]
		if !ok || (body != "hello" && body != long && body != "tail") {
			t.Fatalf("interleaved or unprefixed line: %.80q", line)
		}
	}
}

func TestLinesStopsWhenTheCallbackFails(t *testing.T) {
	stop := errors.New("stop")
	n := 0
	err := Lines(context.Background(), strings.NewReader("a\nb\nc\n"), func([]byte) error {
		n++
		if n == 2 {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) || n != 2 {
		t.Fatalf("err = %v after %d lines", err, n)
	}
}
