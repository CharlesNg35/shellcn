package server

import (
	"fmt"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestATransferMessageKeepsTheCaseOfTheNamesItStartsWith(t *testing.T) {
	names := map[string]bool{"notes": true}
	for in, want := range map[error]string{
		fmt.Errorf("%w: big.bin is larger than ftp accepts", plugin.ErrTooLarge):       "big.bin is larger than ftp accepts",
		fmt.Errorf("%w: notes still holds entries", plugin.ErrConflict):                "notes still holds entries",
		fmt.Errorf("%w: moved what it could, but kept /d", plugin.ErrConflict):         "Moved what it could, but kept /d",
		fmt.Errorf("%w: the listing of /d is not a file list", plugin.ErrInvalidInput): "The listing of /d is not a file list",
	} {
		if got := plainMessage(in, names); got != want {
			t.Errorf("%v → %q, want %q", in, got, want)
		}
	}
}

func TestATransferFailureNamesTheEntryAndSaysWhy(t *testing.T) {
	for in, want := range map[error]string{
		&entryError{path: "/in/a.txt", conn: "box", err: plugin.ErrNotFound}:                           "/in/a.txt on box: it is not there any more; it may have been moved, renamed or deleted",
		&entryError{path: "/in/a.txt", conn: "box", err: plugin.ErrForbidden}:                          "/in/a.txt on box: permission denied",
		&entryError{path: "/d", conn: "nas", err: fmt.Errorf("%w: quota reached", plugin.ErrTooLarge)}: "/d on nas: Quota reached",
		fmt.Errorf("%w: a.txt is larger than box accepts in one file", plugin.ErrTooLarge):             "a.txt is larger than box accepts in one file",
	} {
		if got := transferMessage(in, map[string]bool{"a.txt": true}); got != want {
			t.Errorf("%v → %q, want %q", in, got, want)
		}
	}
}
