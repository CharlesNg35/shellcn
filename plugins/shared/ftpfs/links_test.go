package ftpfs

import (
	"os"
	"testing"

	ftplib "github.com/jlaffaye/ftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

func TestListedEntryKeepsALinkThatMLSTReportedAsAFolder(t *testing.T) {
	listing := []*ftplib.Entry{
		{Name: "real", Type: ftplib.EntryTypeFolder},
		{Name: "to-dir", Type: ftplib.EntryTypeLink, Target: "real"},
	}
	info, ok := listedEntry(listing, "to-dir")
	if !ok || info.Mode()&os.ModeSymlink == 0 || info.IsDir() {
		t.Fatalf("mode = %v, want the link as listed", info.Mode())
	}
	if _, ok := listedEntry(listing, "gone"); ok {
		t.Fatal("an entry missing from the listing is not found")
	}
	var _ filesystem.Lstater = (*Client)(nil)
}
