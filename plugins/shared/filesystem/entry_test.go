package filesystem

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestAnEmptyFileReportsItsSize(t *testing.T) {
	raw, _ := json.Marshal(FileEntry{Name: "empty.log", Path: "/empty.log"})
	if !strings.Contains(string(raw), `"size":0`) {
		t.Fatalf("%s: an empty file must say 0 bytes, not leave the size unknown", raw)
	}
}
