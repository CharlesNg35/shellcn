package smb

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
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
	if _, ok := c.(filesystem.Replacer); !ok {
		t.Fatal("SMB replaces files by renaming over them")
	}
	if _, ok := c.(filesystem.ExclusiveWriter); !ok {
		t.Fatal("SMB creates new files exclusively")
	}
}

func TestBackslashPathsAreRefused(t *testing.T) {
	c := &Client{}
	for _, p := range []string{"/.\\", "/a\\b"} {
		if err := c.CheckPath(p); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("CheckPath(%q) = %v", p, err)
		}
	}
	if err := c.CheckPath("/a/b"); err != nil {
		t.Fatal(err)
	}
	var _ filesystem.PathChecker = c
}
