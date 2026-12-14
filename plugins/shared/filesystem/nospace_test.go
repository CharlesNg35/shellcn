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
	for _, err := range []error{
		&fs.PathError{Op: "write", Path: "/a", Err: syscall.ENOSPC},
		errors.New("cat: write error: No space left on device"),
		errors.New("sh: can't create /a: Disk quota exceeded"),
		errors.New("response error: An operation failed because the disk was full."),
		errors.New("response error: Insufficient quota exists to complete the operation."),
		fmt.Errorf("%w: upload: There is not enough space on the disk.", plugin.ErrUnavailable),
	} {
		got := mapClientError(nil, err)
		if !errors.Is(got, plugin.ErrTooLarge) || got.Error() != NoSpace().Error() {
			t.Fatalf("%v → %v", err, got)
		}
	}
	for _, err := range []error{errors.New("connection reset"), plugin.ErrNotFound} {
		if errors.Is(mapClientError(nil, err), plugin.ErrTooLarge) {
			t.Fatalf("%v read as a full disk", err)
		}
	}
}
