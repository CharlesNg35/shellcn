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
