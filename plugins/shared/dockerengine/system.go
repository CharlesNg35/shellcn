package dockerengine

import (
	"time"

	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// diskUsageCache memoizes `system df`: the daemon walks every layer and volume
// to answer it, so the overview reads it at most once a minute.
var diskUsageCache = SessionCache[dockerclient.DiskUsageResult]{TTL: time.Minute}

// engineInfoCache memoizes /info and /version, which only change on upgrade.
var engineInfoCache = SessionCache[Row]{TTL: 30 * time.Second}

func onePlace() *int { v := 1; return &v }

func DiskUsageColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "type", Label: "Type", Priority: plugin.ColumnPriorityHigh},
		{Key: "total", Label: "Total", Type: plugin.ColumnNumber},
		{Key: "active", Label: "Active", Type: plugin.ColumnNumber},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes},
		{Key: "reclaimable", Label: "Reclaimable", Type: plugin.ColumnBytes},
		{Key: "reclaimablePct", Label: "Reclaimable %", Type: plugin.ColumnPercent, Precision: onePlace(), Priority: plugin.ColumnPriorityLow},
	}
}

// DiskUsage reports `system df`: space per object type and how much a prune
// would reclaim.
func DiskUsage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	du, err := diskUsageCache.Get(s, func() (dockerclient.DiskUsageResult, error) {
		return s.cli.DiskUsage(rc.Ctx, dockerclient.DiskUsageOptions{Containers: true, Images: true, Volumes: true, BuildCache: true})
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	rows := []Row{
		diskUsageRow("Images", du.Images.TotalCount, du.Images.ActiveCount, du.Images.TotalSize, du.Images.Reclaimable),
		diskUsageRow("Containers", du.Containers.TotalCount, du.Containers.ActiveCount, du.Containers.TotalSize, du.Containers.Reclaimable),
		diskUsageRow("Local volumes", du.Volumes.TotalCount, du.Volumes.ActiveCount, du.Volumes.TotalSize, du.Volumes.Reclaimable),
		diskUsageRow("Build cache", du.BuildCache.TotalCount, du.BuildCache.ActiveCount, du.BuildCache.TotalSize, du.BuildCache.Reclaimable),
	}
	return plugin.Page[Row]{Items: rows, Total: ptr(len(rows))}, nil
}

func diskUsageRow(kind string, total, active, size, reclaimable int64) Row {
	pct := 0.0
	if size > 0 {
		pct = float64(reclaimable) / float64(size) * 100
	}
	return Row{"type": kind, "total": total, "active": active, "size": size, "reclaimable": reclaimable, "reclaimablePct": pct}
}

func EngineInfoDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{Sections: []plugin.ObjectDetailSection{
		{Title: "Engine", Fields: []plugin.ObjectDetailField{
			{Key: "name", Label: "Host", Copy: true},
			{Key: "version", Label: "Version"},
			{Key: "apiVersion", Label: "API version"},
			{Key: "os", Label: "Operating system"},
			{Key: "kernel", Label: "Kernel"},
			{Key: "arch", Label: "Architecture"},
		}},
		{Title: "Resources", Fields: []plugin.ObjectDetailField{
			{Key: "cpus", Label: "CPUs", Type: plugin.ColumnNumber},
			{Key: "memory", Label: "Memory", Type: plugin.ColumnBytes},
			{Key: "storageDriver", Label: "Storage driver"},
			{Key: "rootDir", Label: "Root directory", Copy: true},
			{Key: "cgroup", Label: "Cgroup"},
			{Key: "swarm", Label: "Swarm"},
		}},
	}}
}

// EngineInfo summarises the daemon: version, host and capacity.
func EngineInfo(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	row, err := engineInfoCache.Get(s, func() (Row, error) {
		info, err := s.cli.Info(rc.Ctx, dockerclient.InfoOptions{})
		if err != nil {
			return nil, err
		}
		in := info.Info
		row := Row{
			"name":          in.Name,
			"version":       in.ServerVersion,
			"os":            in.OperatingSystem,
			"kernel":        in.KernelVersion,
			"arch":          in.Architecture,
			"cpus":          in.NCPU,
			"memory":        in.MemTotal,
			"storageDriver": in.Driver,
			"rootDir":       in.DockerRootDir,
			"cgroup":        in.CgroupDriver + " v" + in.CgroupVersion,
			"swarm":         string(in.Swarm.LocalNodeState),
		}
		if v, err := s.cli.ServerVersion(rc.Ctx, dockerclient.ServerVersionOptions{}); err == nil {
			row["apiVersion"] = v.APIVersion
			if row["version"] == "" {
				row["version"] = v.Version
			}
		}
		return row, nil
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	return row, nil
}
