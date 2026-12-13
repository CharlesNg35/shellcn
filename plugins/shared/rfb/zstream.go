package rfb

import (
	"compress/flate"
	"errors"
	"io"
)

// zlibStreamHeader opens a zlib stream (deflate, 32K window, valid FCHECK).
// Inflaters ignore its level hint, so it fits every level used later.
var zlibStreamHeader = []byte{0x78, 0x01}

var errStreamBroken = errors.New("rfb: compressed stream abandoned after a failed write")

// zlibStream is one zlib stream spanning a connection, flushed after every
// rectangle. The client's inflater never sees the stream end, so after a sync
// flush (a byte-aligned block boundary) a fresh deflate writer at another
// level continues the same stream: that is how the client's compression
// preset takes effect without reconnecting. If a write fails partway the
// client's inflater would be out of step, so the stream is abandoned for good.
type zlibStream struct {
	dst    io.Writer
	fw     *flate.Writer
	level  int
	broken bool
}

func (s *zlibStream) writeFlush(p []byte, level int) error {
	if s.broken {
		return errStreamBroken
	}
	if level < flate.NoCompression || level > flate.BestCompression {
		level = flate.BestSpeed
	}
	if err := s.write(p, level); err != nil {
		s.broken = true
		s.fw = nil
		return err
	}
	return nil
}

func (s *zlibStream) write(p []byte, level int) error {
	if s.fw == nil {
		if _, err := s.dst.Write(zlibStreamHeader); err != nil {
			return err
		}
	}
	if s.fw == nil || level != s.level {
		fw, err := flate.NewWriter(s.dst, level)
		if err != nil {
			return err
		}
		s.fw, s.level = fw, level
	}
	if _, err := s.fw.Write(p); err != nil {
		return err
	}
	return s.fw.Flush()
}
