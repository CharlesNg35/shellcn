package plugin

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestUploadResultOfReadsTheTypedAnswerAndItsJSON(t *testing.T) {
	want := UploadResult{OK: true, Files: []StoredFile{{Name: "a (2).txt", Size: 4}}, Names: []string{"a (2).txt"}, KeepBoth: KeepBothChecked}
	raw, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for name, answer := range map[string]any{"value": want, "pointer": &want, "raw": json.RawMessage(raw), "map": decoded} {
		got, ok := UploadResultOf(answer)
		if !ok || !slices.Equal(got.Files, want.Files) || got.KeepBoth != want.KeepBoth {
			t.Errorf("%s: got %+v %v", name, got, ok)
		}
	}
}

func TestUploadResultOfFallsBackWhenTheAnswerNamesNoFiles(t *testing.T) {
	var nilResult *UploadResult
	for name, answer := range map[string]any{
		"ok only":    map[string]bool{"ok": true},
		"nil":        nil,
		"nil ptr":    nilResult,
		"not json":   make(chan int),
		"other json": json.RawMessage(`[1,2]`),
		"empty":      UploadResult{OK: true},
	} {
		if got, ok := UploadResultOf(answer); ok {
			t.Errorf("%s: got %+v, want the listing fallback", name, got)
		}
	}
}

func TestCountingReaderCountsWhatWasRead(t *testing.T) {
	c := &CountingReader{Reader: strings.NewReader("hello world")}
	if _, err := io.CopyN(io.Discard, c, 5); err != nil {
		t.Fatal(err)
	}
	if c.N != 5 {
		t.Fatalf("N = %d after 5 bytes", c.N)
	}
	if _, err := io.Copy(io.Discard, c); err != nil {
		t.Fatal(err)
	}
	if c.N != 11 {
		t.Fatalf("N = %d after all of it", c.N)
	}
}
