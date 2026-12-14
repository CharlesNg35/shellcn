package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAFullDiskOrQuotaReadsAsActionable(t *testing.T) {
	// Server texts verbatim, as the SMB and Windows statuses word them.
	smbFull := "response error: An operation failed because the disk was full."
	smbQuota := "response error: Insufficient quota exists to complete the operation."
	windowsFull := "There is not enough space on the disk."
	for _, err := range []error{
		&fs.PathError{Op: "write", Path: "/a", Err: syscall.ENOSPC},
		errors.New("cat: write error: No space left on device"),
		errors.New("sh: can't create /a: Disk quota exceeded"),
		errors.New(smbFull),
		errors.New(smbQuota),
		fmt.Errorf("%w: upload: %s", plugin.ErrUnavailable, windowsFull),
	} {
		got := mapClientError(nil, err)
		if !errors.Is(got, plugin.ErrTooLarge) || got.Error() != NoSpace().Error() {
			t.Fatalf("%v → %v", err, got)
		}
	}
	for _, err := range []error{
		errors.New("connection reset"),
		plugin.ErrNotFound,
		&fs.PathError{Op: "open", Path: "/x/no space left on device", Err: fs.ErrPermission},
		errors.New("open /x/disk quota exceeded/a.txt: permission denied"),
	} {
		if errors.Is(mapClientError(nil, err), plugin.ErrTooLarge) {
			t.Fatalf("%v read as a full disk", err)
		}
	}
}
