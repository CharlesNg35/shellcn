package recording

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func ebmlElement(id []byte, body []byte) []byte {
	size, _ := encodeEBMLSize(uint64(len(body)), 1)
	return append(append(append([]byte(nil), id...), size...), body...)
}

// mediaRecorderWebM mimics a browser MediaRecorder capture: an unknown-size
// Segment whose Info has a timecode scale but no Duration, then clusters.
func mediaRecorderWebM(clusters int, knownSegmentSize bool) []byte {
	header := ebmlElement([]byte{0x1A, 0x45, 0xDF, 0xA3}, ebmlElement([]byte{0x42, 0x82}, []byte("webm")))
	info := ebmlElement([]byte{0x15, 0x49, 0xA9, 0x66}, append(
		ebmlElement([]byte{0x2A, 0xD7, 0xB1}, []byte{0x0F, 0x42, 0x40}), // 1,000,000 ns
		ebmlElement([]byte{0x4D, 0x80}, []byte("Chrome"))...,
	))
	tracks := ebmlElement([]byte{0x16, 0x54, 0xAE, 0x6B}, []byte{0xAE, 0x80})
	body := append(append([]byte(nil), info...), tracks...)
	for i := range clusters {
		body = append(body, ebmlElement([]byte{0x1F, 0x43, 0xB6, 0x75}, bytes.Repeat([]byte{byte(i)}, 64))...)
	}
	segment := []byte{0x18, 0x53, 0x80, 0x67}
	if knownSegmentSize {
		size, _ := encodeEBMLSize(uint64(len(body)), 4)
		segment = append(segment, size...)
	} else {
		segment = append(segment, 0x01, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF)
	}
	return append(append(header, segment...), body...)
}

// readDuration walks a patched file back to Info > Duration, in milliseconds.
func readDuration(t *testing.T, b []byte) float64 {
	t.Helper()
	_, n, _ := readEBMLID(b)
	size, sn, _ := readEBMLSize(b[n:])
	pos := n + sn + int(size)
	_, n, _ = readEBMLID(b[pos:])
	_, sn, _ = readEBMLSize(b[pos+n:])
	pos += n + sn
	for pos < len(b) {
		id, n, _ := readEBMLID(b[pos:])
		size, sn, _ := readEBMLSize(b[pos+n:])
		if id == ebmlIDInfo {
			body := b[pos+n+sn : pos+n+sn+int(size)]
			for p := 0; p < len(body); {
				cid, cn, _ := readEBMLID(body[p:])
				csize, csn, _ := readEBMLSize(body[p+cn:])
				if cid == ebmlIDDuration && csize == 8 {
					return math.Float64frombits(binary.BigEndian.Uint64(body[p+cn+csn:]))
				}
				p += cn + csn + int(csize)
			}
			t.Fatal("Info has no Duration")
		}
		pos += n + sn + int(size)
	}
	t.Fatal("no Info element")
	return 0
}

func TestWebMWithDurationInsertsDuration(t *testing.T) {
	for _, known := range []bool{false, true} {
		src := mediaRecorderWebM(3, known)
		out, ok := webmWithDuration(src, 42_500)
		if !ok {
			t.Fatalf("known segment size %v: patch failed", known)
		}
		if got := readDuration(t, out); got != 42_500 {
			t.Fatalf("duration = %v, want 42500", got)
		}
		if len(out) != len(src)+11 {
			t.Fatalf("patched length = %d, want %d", len(out), len(src)+11)
		}
		if !bytes.HasSuffix(out, src[len(src)-3*66:]) {
			t.Fatal("clusters changed")
		}
		if known {
			_, n, _ := readEBMLID(out)
			hsize, hn, _ := readEBMLSize(out[n:])
			segAt := n + hn + int(hsize) + 4
			segSize, sn, _ := readEBMLSize(out[segAt:])
			if int(segSize) != len(out)-segAt-sn {
				t.Fatalf("segment size %d does not cover the patched body (%d)", segSize, len(out)-segAt-sn)
			}
		}
	}
}

func TestWebMWithDurationRejectsOtherData(t *testing.T) {
	if _, ok := webmWithDuration([]byte("AAAA"), 1000); ok {
		t.Fatal("patched non-WebM bytes")
	}
	truncated := mediaRecorderWebM(1, false)[:40]
	if _, ok := webmWithDuration(truncated, 1000); ok {
		t.Fatal("patched a header cut before Info")
	}
}

func TestFinalizeSealsWebMDurationAndDropsPart(t *testing.T) {
	e, _, blobs := newChunkEngine(t)
	ctx := context.Background()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return start }
	row, err := e.BeginChunked(ctx, desktopInfo(), plugin.FormatWebMCanvas)
	if err != nil {
		t.Fatal(err)
	}
	src := mediaRecorderWebM(4, false)
	half := len(src) / 2
	if err := e.AppendChunk(ctx, row.ID, "u1", 0, src[:half]); err != nil {
		t.Fatal(err)
	}
	if err := e.AppendChunk(ctx, row.ID, "u1", 1, src[half:]); err != nil {
		t.Fatal(err)
	}
	e.now = func() time.Time { return start.Add(90 * time.Second) }
	fin, err := e.FinalizeChunked(ctx, row.ID, "u1")
	if err != nil {
		t.Fatal(err)
	}
	rc, err := blobs.Open(ctx, fin.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(rc)
	_ = rc.Close()
	if got := readDuration(t, data); got != 90_000 {
		t.Fatalf("duration = %v ms, want 90000", got)
	}
	if fin.Size != int64(len(data)) || fin.DurationMS != 90_000 {
		t.Fatalf("metadata = size %d duration %d, want %d / 90000", fin.Size, fin.DurationMS, len(data))
	}
	if _, err := blobs.Size(ctx, fin.StorageKey+".part"); err == nil {
		t.Fatal("part blob left behind after finalize")
	}
}

func TestReapStaleChunkedUsesInactivityNotAge(t *testing.T) {
	e, st, _ := newChunkEngine(t)
	ctx := context.Background()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	e.now = func() time.Time { return now }
	active, _ := e.BeginChunked(ctx, desktopInfo(), plugin.FormatWebMCanvas)
	idle, _ := e.BeginChunked(ctx, desktopInfo(), plugin.FormatWebMCanvas)

	for i := range 30 { // a 30-hour session that keeps uploading
		now = now.Add(time.Hour)
		if err := e.AppendChunk(ctx, active.ID, "u1", i, []byte("x")); err != nil {
			t.Fatal(err)
		}
		e.ReapStaleChunked(ctx, 2*time.Hour)
	}
	if _, err := e.chunkedFor(active.ID, "u1"); err != nil {
		t.Fatalf("long but active recording was reaped: %v", err)
	}
	if _, err := e.chunkedFor(idle.ID, "u1"); err == nil {
		t.Fatal("idle recording was not reaped")
	}
	if row, _ := st.Recordings.Get(ctx, idle.ID); row.Status != "discarded" {
		t.Fatalf("idle recording status = %q, want discarded", row.Status)
	}
}
