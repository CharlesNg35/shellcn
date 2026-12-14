package filesystem

import (
	"errors"
	"fmt"
	"strings"
	"syscall"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// NoSpace is the error for a write the server refused because its disk or
// the account's quota is full. It is not retryable until space is freed.
func NoSpace() error {
	return fmt.Errorf("%w: the server has no space left for this (its disk is full or a quota is reached); free some space there or choose another location, then try again", plugin.ErrTooLarge)
}

// noSpaceTexts are how servers and tools word a full disk or quota when they
// give no typed error: Unix errno text, Windows/SMB status text and HTTP 507.
var noSpaceTexts = []string{
	"no space left on device",
	"disk quota exceeded",
	"disk was full",
	"not enough space on the disk",
	"insufficient quota",
	"insufficient storage",
}

func isNoSpace(err error) bool {
	if errors.Is(err, syscall.ENOSPC) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, text := range noSpaceTexts {
		if strings.Contains(msg, text) {
			return true
		}
	}
	return false
}
