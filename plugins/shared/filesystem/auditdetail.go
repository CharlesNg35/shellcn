package filesystem

import (
	"fmt"
	"io/fs"
	"strings"
)

const auditListMax = 20

// auditList keeps an audit record readable for a large selection.
func auditList(items []string) string {
	if len(items) <= auditListMax {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(items[:auditListMax], ", "), len(items)-auditListMax)
}

// unixMode is the octal mode a chmod takes, special bits included.
func unixMode(m fs.FileMode) fs.FileMode {
	out := m.Perm()
	if m&fs.ModeSetuid != 0 {
		out |= 0o4000
	}
	if m&fs.ModeSetgid != 0 {
		out |= 0o2000
	}
	if m&fs.ModeSticky != 0 {
		out |= 0o1000
	}
	return out
}
