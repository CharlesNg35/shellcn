package plugin

import (
	"io"
	"strings"
	"time"
)

// LogLine is one line of a logs stream in the format the log viewer parses:
// "[source] " when Source is set, then At as an RFC 3339 timestamp when it is
// not zero, then Text. The viewer shows the source and time in their own
// columns and filters on them.
type LogLine struct {
	Source string
	At     time.Time
	Text   string
}

var logLineEscaper = strings.NewReplacer("\r\n", `\n`, "\n", `\n`, "\r", `\r`)

// WriteLogLine writes line as exactly one line of a logs stream: line breaks
// inside Text are escaped, so a multi-line message cannot forge more lines.
func WriteLogLine(w io.Writer, line LogLine) error {
	var b strings.Builder
	if line.Source != "" {
		b.WriteString("[")
		b.WriteString(strings.NewReplacer("]", ")", "\n", " ", "\r", " ").Replace(line.Source))
		b.WriteString("] ")
	}
	if !line.At.IsZero() {
		b.WriteString(line.At.UTC().Format(time.RFC3339Nano))
		b.WriteString(" ")
	}
	b.WriteString(logLineEscaper.Replace(line.Text))
	b.WriteString("\n")
	_, err := io.WriteString(w, b.String())
	return err
}
