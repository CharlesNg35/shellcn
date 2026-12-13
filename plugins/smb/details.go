package smb

import (
	"context"
	"fmt"

	smb2 "github.com/cloudsoda/go-smb2"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
)

var dosAttributes = []filesystem.AttributeName{
	{Bit: 0x1, Name: "Read-only"},
	{Bit: 0x2, Name: "Hidden"},
	{Bit: 0x4, Name: "System"},
	{Bit: 0x20, Name: "Archive"},
	{Bit: 0x100, Name: "Temporary"},
	{Bit: 0x200, Name: "Sparse"},
	{Bit: 0x400, Name: "Reparse point"},
	{Bit: 0x800, Name: "Compressed"},
	{Bit: 0x1000, Name: "Offline"},
	{Bit: 0x2000, Name: "Not indexed"},
	{Bit: 0x4000, Name: "Encrypted"},
}

// Details shows what Explorer's General and Security tabs do: DOS
// attributes, the four NTFS times, the size on disk, and the owner and access
// list. A server that refuses to read the security descriptor still answers
// the rest.
func (c *Client) Details(_ context.Context, p string) ([]filesystem.DetailSection, error) {
	info, err := c.share.Lstat(smbPath(p))
	if err != nil {
		return nil, err
	}
	var general filesystem.Rows
	if st, ok := info.(*smb2.FileStat); ok {
		general.Add("Attributes", filesystem.FormatAttributes(st.FileAttributes, dosAttributes))
		general.Time("Created", st.CreationTime)
		general.Time("Accessed", st.LastAccessTime)
		general.Time("Changed", st.ChangeTime)
		if !info.IsDir() {
			general.Add("Size on disk", fmt.Sprintf("%d bytes", st.AllocationSize))
		}
	}
	sections := general.Section("SMB")
	sd, err := c.share.SecurityInfo(smbPath(p), smb2.OwnerSecurityInformation|smb2.GroupSecurityInformation|smb2.DACLSecurityInformation)
	if err != nil || sd == nil {
		return sections, nil
	}
	return append(sections, securityRows(sd.String()).Section("Security")...), nil
}

// securityRows splits an SDDL string into its owner, group and access list.
func securityRows(sddl string) filesystem.Rows {
	var rows filesystem.Rows
	parts := sddlParts(sddl)
	rows.Mono("Owner", parts["O"])
	rows.Mono("Group", parts["G"])
	rows.Mono("Access list", parts["D"])
	return rows
}

// sddlParts splits "O:BAG:SYD:PAI(A;;FA;;;SY)" by its section markers: a
// colon outside an ACE's parentheses follows the one-letter section name.
func sddlParts(sddl string) map[string]string {
	out := map[string]string{}
	key, start, depth := "", 0, 0
	for i := 1; i < len(sddl); i++ {
		switch sddl[i] {
		case '(':
			depth++
		case ')':
			depth--
		case ':':
			if depth != 0 {
				continue
			}
			if key != "" {
				out[key] = sddl[start : i-1]
			}
			key, start = sddl[i-1:i], i+1
		}
	}
	if key != "" {
		out[key] = sddl[start:]
	}
	return out
}

var _ filesystem.Detailer = (*Client)(nil)
