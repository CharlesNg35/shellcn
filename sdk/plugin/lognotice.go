package plugin

import (
	"fmt"
	"io"
	"strings"
)

// LogNoticeMark starts a line of a logs stream that is a notice from the
// plugin about the stream itself ("no pods found", "showing 10 of 14 pods"),
// not a line the source logged. Viewers show it once, apart from the log, and
// never treat it as new output.
const LogNoticeMark = "\x1e"

// LogNotice formats one notice line for a logs stream.
func LogNotice(format string, args ...any) []byte {
	text := strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " ")
	return []byte(LogNoticeMark + text + "\n")
}

// WriteLogNotice writes one notice line to a logs stream.
func WriteLogNotice(w io.Writer, format string, args ...any) error {
	_, err := w.Write(LogNotice(format, args...))
	return err
}
