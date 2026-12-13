package smb

import "testing"

func TestSecurityRowsSplitTheDescriptor(t *testing.T) {
	cases := map[string]map[string]string{
		"O:BAG:SYD:PAI(A;;FA;;;SY)(A;OICI;0x1200a9;;;BU)":         {"O": "BA", "G": "SY", "D": "PAI(A;;FA;;;SY)(A;OICI;0x1200a9;;;BU)"},
		"O:S-1-5-21-1-2-3-1001G:S-1-5-21-1-2-3-513D:(A;;FA;;;WD)": {"O": "S-1-5-21-1-2-3-1001", "G": "S-1-5-21-1-2-3-513", "D": "(A;;FA;;;WD)"},
		"D:(A;;FA;;;WD)": {"D": "(A;;FA;;;WD)"},
	}
	for sddl, want := range cases {
		got := sddlParts(sddl)
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", sddl, k, got[k], v)
			}
		}
		if len(got) != len(want) {
			t.Errorf("%s: parts = %v", sddl, got)
		}
	}
	rows := securityRows("O:BAG:SYD:(A;;FA;;;SY)")
	if len(rows) != 3 || rows[0].Label != "Owner" || !rows[0].Mono || rows[2].Value != "(A;;FA;;;SY)" {
		t.Fatalf("rows = %+v", rows)
	}
}
