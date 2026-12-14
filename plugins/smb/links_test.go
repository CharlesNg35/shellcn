package smb

import (
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
	smb2 "github.com/cloudsoda/go-smb2"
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

func TestRecursiveDeleteTurnsOnOnlyWhenTheConnectionSaysLinksAreVisible(t *testing.T) {
	for _, c := range []struct {
		config map[string]any
		hidden bool
	}{
		{map[string]any{}, true},
		{map[string]any{"links_visible": false}, true},
		{map[string]any{"links_visible": true}, false},
	} {
		c.config["host"], c.config["share"], c.config["auth"] = "h", "s", "guest"
		opts, err := parseOptions(plugin.ConnectConfig{Config: c.config})
		if err != nil {
			t.Fatal(err)
		}
		client := &Client{linksVisible: opts.LinksVisible}
		if client.MayHideLinks() != c.hidden {
			t.Fatalf("config %v: MayHideLinks = %v", c.config, !c.hidden)
		}
	}
}

func TestAFullShareReadsAsNoSpace(t *testing.T) {
	c := &Client{}
	for _, code := range []uint32{statusDiskFull, statusQuotaExceeded} {
		if err := c.MapError(&smb2.ResponseError{Code: code}); !errors.Is(err, plugin.ErrTooLarge) {
			t.Fatalf("%#x → %v", code, err)
		}
	}
	if err := c.MapError(&smb2.ResponseError{Code: 0xC0000022}); err != nil {
		t.Fatalf("access denied → %v", err)
	}
}
