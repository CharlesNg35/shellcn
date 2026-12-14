package sshsftp

import (
	"errors"
	"testing"

	"github.com/pkg/sftp"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestAFullSFTPServerReadsAsNoSpace(t *testing.T) {
	for _, code := range []uint32{sshFxNoSpaceOnFilesystem, sshFxQuotaExceeded} {
		if err := (sftpFS{}).MapError(&sftp.StatusError{Code: code}); !errors.Is(err, plugin.ErrTooLarge) {
			t.Fatalf("%d → %v", code, err)
		}
	}
	if err := (sftpFS{}).MapError(&sftp.StatusError{Code: 4}); err != nil {
		t.Fatalf("a plain failure → %v", err)
	}
}
