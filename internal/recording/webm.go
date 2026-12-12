package recording

import (
	"encoding/binary"
	"math"
)

// EBML element IDs (marker bits included) used to locate Segment > Info.
const (
	ebmlIDHeader        = 0x1A45DFA3
	ebmlIDSegment       = 0x18538067
	ebmlIDInfo          = 0x1549A966
	ebmlIDCluster       = 0x1F43B675
	ebmlIDDuration      = 0x4489
	ebmlIDTimecodeScale = 0x2AD7B1

	defaultTimecodeScale = 1_000_000 // nanoseconds per timecode unit
)

// webmWithDuration returns head with Segment > Info > Duration set to
// durationMS. Browser MediaRecorder output streams with no Duration, so players
// cannot seek it; the header is patched once at finalize instead of the browser
// keeping and re-uploading the whole capture. head must hold the complete Info
// element; ok is false when it does not parse, and the caller keeps the bytes.
func webmWithDuration(head []byte, durationMS int64) ([]byte, bool) {
	id, n, ok := readEBMLID(head)
	if !ok || id != ebmlIDHeader {
		return nil, false
	}
	size, sn, ok := readEBMLSize(head[n:])
	if !ok {
		return nil, false
	}
	pos := n + sn + int(size)
	if pos > len(head) {
		return nil, false
	}
	id, n, ok = readEBMLID(head[pos:])
	if !ok || id != ebmlIDSegment {
		return nil, false
	}
	segSizeAt := pos + n
	segSize, segSizeLen, ok := readEBMLSize(head[segSizeAt:])
	if !ok {
		return nil, false
	}
	segUnknown := isUnknownSize(head[segSizeAt : segSizeAt+segSizeLen])
	pos = segSizeAt + segSizeLen

	for pos < len(head) {
		id, n, ok := readEBMLID(head[pos:])
		if !ok || id == ebmlIDCluster {
			return nil, false
		}
		size, sn, ok := readEBMLSize(head[pos+n:])
		if !ok {
			return nil, false
		}
		bodyAt := pos + n + sn
		end := bodyAt + int(size)
		if end > len(head) || end < bodyAt {
			return nil, false
		}
		if id != ebmlIDInfo {
			pos = end
			continue
		}
		info, ok := infoWithDuration(head[bodyAt:end], durationMS)
		if !ok {
			return nil, false
		}
		delta := len(info) - int(size)
		infoSize, ok := encodeEBMLSize(uint64(len(info)), sn)
		if !ok {
			return nil, false
		}
		delta += len(infoSize) - sn
		out := make([]byte, 0, len(head)+delta)
		out = append(out, head[:segSizeAt]...)
		if segUnknown {
			out = append(out, head[segSizeAt:segSizeAt+segSizeLen]...)
		} else {
			enc, ok := encodeEBMLSize(segSize+uint64(delta), segSizeLen)
			if !ok {
				return nil, false
			}
			out = append(out, enc...)
		}
		out = append(out, head[segSizeAt+segSizeLen:pos+n]...)
		out = append(out, infoSize...)
		out = append(out, info...)
		return append(out, head[end:]...), true
	}
	return nil, false
}

// infoWithDuration rewrites an Info body so it carries Duration, overwriting
// an existing value in place or appending a float64 element.
func infoWithDuration(body []byte, durationMS int64) ([]byte, bool) {
	scale := uint64(defaultTimecodeScale)
	durationAt, durationLen := -1, 0
	for pos := 0; pos < len(body); {
		id, n, ok := readEBMLID(body[pos:])
		if !ok {
			return nil, false
		}
		size, sn, ok := readEBMLSize(body[pos+n:])
		if !ok || pos+n+sn+int(size) > len(body) {
			return nil, false
		}
		value := body[pos+n+sn : pos+n+sn+int(size)]
		switch id {
		case ebmlIDTimecodeScale:
			if v := readUint(value); v > 0 {
				scale = v
			}
		case ebmlIDDuration:
			durationAt, durationLen = pos+n+sn, int(size)
		}
		pos += n + sn + int(size)
	}
	units := float64(durationMS) * 1e6 / float64(scale)
	out := append([]byte(nil), body...)
	switch durationLen {
	case 4:
		binary.BigEndian.PutUint32(out[durationAt:], math.Float32bits(float32(units)))
		return out, true
	case 8:
		binary.BigEndian.PutUint64(out[durationAt:], math.Float64bits(units))
		return out, true
	case 0:
		elem := []byte{0x44, 0x89, 0x88, 0, 0, 0, 0, 0, 0, 0, 0}
		binary.BigEndian.PutUint64(elem[3:], math.Float64bits(units))
		return append(out, elem...), true
	default:
		return nil, false
	}
}

func readEBMLID(b []byte) (uint32, int, bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n := 1
	for mask := byte(0x80); b[0]&mask == 0; mask >>= 1 {
		n++
	}
	if n > 4 || len(b) < n {
		return 0, 0, false
	}
	var id uint32
	for _, c := range b[:n] {
		id = id<<8 | uint32(c)
	}
	return id, n, true
}

func readEBMLSize(b []byte) (uint64, int, bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n := 1
	for mask := byte(0x80); b[0]&mask == 0; mask >>= 1 {
		n++
	}
	if len(b) < n {
		return 0, 0, false
	}
	v := uint64(b[0] & (0xff >> n))
	for _, c := range b[1:n] {
		v = v<<8 | uint64(c)
	}
	return v, n, true
}

func isUnknownSize(field []byte) bool {
	v, n, _ := readEBMLSize(field)
	return v == 1<<(7*n)-1
}

// encodeEBMLSize writes v as a size of at least minLen bytes.
func encodeEBMLSize(v uint64, minLen int) ([]byte, bool) {
	for n := max(minLen, 1); n <= 8; n++ {
		if v < 1<<(7*n)-1 {
			out := make([]byte, n)
			for i := n - 1; i >= 0; i-- {
				out[i] = byte(v)
				v >>= 8
			}
			out[0] |= 0x80 >> (n - 1)
			return out, true
		}
	}
	return nil, false
}

func readUint(b []byte) uint64 {
	var v uint64
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}
