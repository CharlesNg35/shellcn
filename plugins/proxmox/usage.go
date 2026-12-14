package proxmox

import "github.com/charlesng35/shellcn/sdk/plugin"

func cpuUsage() *plugin.UsageSpec {
	return &plugin.UsageSpec{PercentKey: "cpu", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}
}

// guestCPUUsage shows a guest's CPU share next to its core count.
func guestCPUUsage() *plugin.UsageSpec {
	u := cpuUsage()
	u.TotalKey, u.TotalType, u.TotalLabel, u.Unit = "cpuTotal", plugin.ColumnNumber, "of", "CPU(s)"
	return u
}

// bytesUsage reads <prefix>Used and <prefix>Total beside the percentage.
func bytesUsage(percentKey, prefix string, warn, critical float64) *plugin.UsageSpec {
	return &plugin.UsageSpec{
		PercentKey: percentKey, UsedKey: prefix + "Used", TotalKey: prefix + "Total",
		UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes,
		WarnAt: plugin.Threshold(warn), CriticalAt: plugin.Threshold(critical),
	}
}
