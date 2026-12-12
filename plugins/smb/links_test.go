package smb

import (
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

func TestClientNeverDeletesThroughAHiddenLink(t *testing.T) {
	var c filesystem.Client = &Client{}
	hider, ok := c.(filesystem.LinkHider)
	if !ok || !hider.MayHideLinks() {
		t.Fatal("SMB must declare that links can look like folders, so recursive deletes stay off")
	}
	if _, ok := c.(filesystem.Lstater); !ok {
		t.Fatal("SMB must stat without following reparse-point links")
	}
}
