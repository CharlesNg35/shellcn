package plugin

import (
	"encoding/json"
	"io"
)

// StoredFile is one file an upload route wrote: the name it was stored under,
// which differs from the one sent when keep both picked a free copy name, and
// the bytes written.
type StoredFile struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// UploadResult is an upload route's answer. Files lists what was stored, in
// the order the files were sent, so a caller learns each stored name without
// listing the folder. Names repeats the stored names for keep both.
type UploadResult struct {
	OK       bool         `json:"ok"`
	Files    []StoredFile `json:"files,omitempty"`
	Names    []string     `json:"names,omitempty"`
	KeepBoth KeepBothMode `json:"keepBoth,omitempty"`
}

// UploadResultOf reads an upload route's answer as an UploadResult, whether
// the route returned one or its JSON (a plugin served over gRPC). It reports
// false when the answer does not say what was stored, so the caller falls back
// to listing the folder.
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
	return out, len(out.Files) > 0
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
