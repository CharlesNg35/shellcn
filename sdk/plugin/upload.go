package plugin

import (
	"encoding/json"
	"io"
	"strings"
)

// StoredFile is one file an upload route wrote: the name it was stored under,
// which differs from the one sent when keep both picked a free copy name, and
// Size, the bytes the route read from the upload stream and handed to storage.
// Size is what the route saw, not what storage confirms holding: a store that
// truncates silently still reports the full count.
type StoredFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// UploadResult is an upload route's answer. Files lists what was stored, in
// the order the files were sent, so a caller learns each stored name without
// guessing from listings. Names is the older keep-both answer the browser
// reads; it repeats Files' names.
type UploadResult struct {
	OK       bool         `json:"ok"`
	Files    []StoredFile `json:"files,omitempty"`
	Names    []string     `json:"names,omitempty"`
	KeepBoth KeepBothMode `json:"keepBoth,omitempty"`
}

// UploadResultOf reads an upload route's answer as an UploadResult, whether
// the route returned one or its JSON (a plugin served over gRPC). It reports
// false, so the caller falls back to listing the folder, when the answer names
// no files or is one no honest route gives: not ok, a name that is empty, "."
// or "..", or holds a path separator, or a negative size.
//
// The answer is a hint from the plugin, not proof. A caller must also require
// one entry per file it sent, and still confirm each named file in a listing
// of the target folder at the bytes it sent: the answer picks the name, the
// listing proves it.
func UploadResultOf(result any) (UploadResult, bool) {
	var out UploadResult
	switch r := result.(type) {
	case UploadResult:
		out = r
	case *UploadResult:
		if r == nil {
			return UploadResult{}, false
		}
		out = *r
	default:
		raw, err := json.Marshal(result)
		if err != nil || json.Unmarshal(raw, &out) != nil {
			return UploadResult{}, false
		}
	}
	if !out.OK || len(out.Files) == 0 {
		return UploadResult{}, false
	}
	for _, f := range out.Files {
		if !storedName(f.Name) || f.Size < 0 {
			return UploadResult{}, false
		}
	}
	return out, true
}

// storedName reports whether name is a plain entry name in the target folder.
func storedName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\")
}

// CountingReader counts the bytes read through it, so an upload route can say
// how many it stored.
type CountingReader struct {
	io.Reader
	N int64
}

func (c *CountingReader) Read(p []byte) (int, error) {
	n, err := c.Reader.Read(p)
	c.N += int64(n)
	return n, err
}
