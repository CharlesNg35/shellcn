package rdp

import (
	"net"
	"testing"

	"github.com/x90skysn3k/grdp/core"
	"github.com/x90skysn3k/grdp/protocol/nla"
	"github.com/x90skysn3k/grdp/protocol/sec"
	"github.com/x90skysn3k/grdp/protocol/t125"
	"github.com/x90skysn3k/grdp/protocol/tpkt"
	"github.com/x90skysn3k/grdp/protocol/x224"
)

func TestGrdpSettingsAreReachable(t *testing.T) {
	silenceGlog()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	stack := tpkt.New(core.NewSocketLayer(a), nla.NewNTLMv2("", "", ""))
	mcs := t125.NewMCSClient(x224.New(stack))
	secLayer := sec.NewClient(mcs)
	if mcsNetworkData(mcs) == nil {
		t.Fatal("grdp's client network data moved: the clipboard channel cannot be registered")
	}
	if mcsCoreData(mcs) == nil {
		t.Fatal("grdp's client core data moved: the keyboard layout cannot be set")
	}
	info := secInfo(secLayer)
	if info == nil || info.ExtendedInfo == nil {
		t.Fatal("grdp's logon info moved: performance flags cannot be set")
	}
}

func TestLogonSettingsReachGrdp(t *testing.T) {
	silenceGlog()
	a, b := net.Pipe()
	t.Cleanup(func() { _ = a.Close(); _ = b.Close() })
	stack := tpkt.New(core.NewSocketLayer(a), nla.NewNTLMv2("", "", ""))
	mcs := t125.NewMCSClient(x224.New(stack))
	secLayer := sec.NewClient(mcs)
	applyLogonSettings(mcs, secLayer, rdpOptions{keyboard: 0x040c, perf: performanceFlags(speedLow), program: "notepad.exe", folder: "C:\\Temp"})
	if got := mcsCoreData(mcs).KbdLayout; uint32(got) != 0x040c {
		t.Fatalf("keyboard layout %#x", got)
	}
	info := secInfo(secLayer)
	if info.ExtendedInfo.PerformanceFlags != performanceFlags(speedLow) {
		t.Fatalf("performance flags %#x", info.ExtendedInfo.PerformanceFlags)
	}
	if string(info.AlternateShell) != string(utf16z("notepad.exe")) || string(info.WorkingDir) != string(utf16z("C:\\Temp")) {
		t.Fatal("start program or folder not set")
	}
	if info.Flag&sec.INFO_RAIL != 0 {
		t.Fatal("a start program must not ask for a RemoteApp session")
	}
}
