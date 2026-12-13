package plugin

import (
	"fmt"
	"io"
	"strings"
	"sync"
)

// LogNoticeMark starts a line of a logs stream that is a notice from the
// plugin about the stream itself ("no pods found", "showing 10 of 14 pods"),
// not a line the source logged. Viewers show it once, apart from the log, and
// never treat it as new output.
const LogNoticeMark = "\x1e"

const noticeMark byte = 0x1e

// GuardLogStream wraps a logs stream so nothing a source logs can pose as a
// notice or a resume cursor: either mark is dropped wherever a written line
// (or a carriage-return redraw of it) starts, and only WriteLogNotice and
// WriteLogCursor put one on the wire.
func GuardLogStream(cs ClientStream) ClientStream {
	if _, ok := cs.(*logStream); ok {
		return cs
	}
	return &logStream{ClientStream: cs, segmentStart: true, lineEnded: true}
}

// UnguardLogStream returns the stream under a guard, for a relay whose bytes
// were already guarded where the handler ran.
func UnguardLogStream(cs ClientStream) ClientStream {
	if g, ok := cs.(*logStream); ok {
		return g.ClientStream
	}
	return cs
}

type logStream struct {
	ClientStream
	mu           sync.Mutex
	segmentStart bool
	lineEnded    bool
}

func (s *logStream) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []byte
	start := s.segmentStart
	for i, b := range p {
		if start && (b == noticeMark || b == cursorMark) {
			if out == nil {
				out = append(make([]byte, 0, len(p)), p[:i]...)
			}
			continue
		}
		if out != nil {
			out = append(out, b)
		}
		start = b == '\n' || b == '\r'
	}
	if out == nil {
		out = p
	}
	if len(out) > 0 {
		if _, err := s.ClientStream.Write(out); err != nil {
			return 0, err
		}
		s.lineEnded = out[len(out)-1] == '\n'
	}
	s.segmentStart = start
	return len(p), nil
}

func (s *logStream) writeControl(line string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.lineEnded {
		line = "\n" + line
	}
	_, err := s.ClientStream.Write([]byte(line))
	s.segmentStart, s.lineEnded = true, true
	return err
}

// WriteLogNotice writes one notice line to a logs stream, ending a partial
// source line first so the notice stands on its own line.
func WriteLogNotice(w io.Writer, format string, args ...any) error {
	line := LogNoticeMark + strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " ") + "\n"
	if g, ok := w.(*logStream); ok {
		return g.writeControl(line)
	}
	_, err := io.WriteString(w, line)
	return err
}
