package ftpfs

import (
	"errors"
	"net/textproto"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAFullFTPServerReadsAsNoSpace(t *testing.T) {
	c := &Client{}
	for _, code := range []int{452, 552} {
		if err := c.MapError(&textproto.Error{Code: code, Msg: "Insufficient storage space"}); !errors.Is(err, plugin.ErrTooLarge) {
			t.Fatalf("%d → %v", code, err)
		}
	}
}
