package ftpfs

import (
	"os"
	"testing"

	ftplib "github.com/jlaffaye/ftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

func TestListedEntryKeepsALinkThatMLSTReportedAsAFolder(t *testing.T) {
	followed := ftpInfo{entry: &ftplib.Entry{Name: "to-dir", Type: ftplib.EntryTypeFolder}}
	listing := []*ftplib.Entry{
		{Name: "real", Type: ftplib.EntryTypeFolder},
		{Name: "to-dir", Type: ftplib.EntryTypeLink, Target: "real"},
	}
	info := listedEntry(listing, "to-dir", followed)
	if info.Mode()&os.ModeSymlink == 0 || info.IsDir() {
		t.Fatalf("mode = %v, want the link as listed", info.Mode())
	}
	if got := listedEntry(listing, "gone", followed); got != followed {
		t.Fatal("an entry missing from the listing keeps the direct stat")
	}
	var _ filesystem.Lstater = (*Client)(nil)
}
