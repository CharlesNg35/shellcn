package hostmonitor

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const smartTimeout = 10 * time.Second

// Drives lists the host's physical block devices with their SMART health when
// smartctl is installed. Partitions, loop, RAM and device-mapper devices are
// left out: they have no drive behind them.
func (l *Local) Drives(ctx context.Context) ([]Row, error) {
	if runtime.GOOS != "linux" {
		return []Row{}, nil
	}
	root := filepath.Join(sysRoot(), "block")
	entries, err := os.ReadDir(root)
	if err != nil {
		return []Row{}, nil
	}
	smartctl, _ := exec.LookPath("smartctl")
	rows := make([]Row, 0, len(entries))
	for _, entry := range entries {
		dir := filepath.Join(root, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "device")); err != nil {
			continue
		}
		row := blockDevice(entry.Name(), dir)
		if smartctl != "" {
			smartInto(ctx, row, smartctl, "/dev/"+entry.Name())
		} else {
			row["health"] = "unavailable"
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i]["name"].(string) < rows[j]["name"].(string) })
	return rows, nil
}

func blockDevice(name, dir string) Row {
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(dir, rel))
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(b))
	}
	sectors, _ := strconv.ParseUint(read("size"), 10, 64)
	rotational := read("queue/rotational") == "1"
	kind := "SSD"
	switch {
	case strings.HasPrefix(name, "nvme"):
		kind = "NVMe"
	case rotational:
		kind = "HDD"
	}
	serial := read("device/serial")
	if serial == "" {
		serial = read("serial")
	}
	return Row{
		"_id":       name,
		"name":      name,
		"model":     strings.Join(strings.Fields(read("device/vendor")+" "+read("device/model")), " "),
		"serial":    serial,
		"type":      kind,
		"size":      sectors * 512,
		"removable": read("removable") == "1",
		"health":    "unknown",
	}
}

// smartReport is the part of `smartctl --json` output the drive list shows.
type smartReport struct {
	SmartStatus *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature struct {
		Current *float64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime struct {
		Hours *float64 `json:"hours"`
	} `json:"power_on_time"`
	ATA struct {
		Table []struct {
			ID  int `json:"id"`
			Raw struct {
				Value float64 `json:"value"`
			} `json:"raw"`
		} `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *struct {
		PercentageUsed *float64 `json:"percentage_used"`
		MediaErrors    *float64 `json:"media_errors"`
	} `json:"nvme_smart_health_information_log"`
}

func smartInto(ctx context.Context, row Row, smartctl, device string) {
	ctx, cancel := context.WithTimeout(ctx, smartTimeout)
	defer cancel()
	// smartctl's exit status is a bit mask that is non-zero for many healthy
	// drives too, so the JSON on stdout is read whatever the status.
	out, _ := exec.CommandContext(ctx, smartctl, "--json=c", "-H", "-A", "-i", device).Output()
	applySmart(row, out)
}

func applySmart(row Row, out []byte) {
	var r smartReport
	if len(out) == 0 || json.Unmarshal(out, &r) != nil || r.SmartStatus == nil {
		return
	}
	row["health"] = "failing"
	if r.SmartStatus.Passed {
		row["health"] = "passed"
	}
	if r.Temperature.Current != nil {
		row["temperature"] = *r.Temperature.Current
	}
	if r.PowerOnTime.Hours != nil {
		row["powerOnSeconds"] = *r.PowerOnTime.Hours * 3600
	}
	for _, attr := range r.ATA.Table {
		if attr.ID == 5 {
			row["reallocated"] = attr.Raw.Value
		}
	}
	if r.NVMe != nil {
		if r.NVMe.PercentageUsed != nil {
			row["wearPct"] = *r.NVMe.PercentageUsed
		}
		if r.NVMe.MediaErrors != nil {
			row["mediaErrors"] = *r.NVMe.MediaErrors
		}
	}
}

func sysRoot() string {
	if root := os.Getenv("HOST_SYS"); root != "" {
		return root
	}
	return "/sys"
}
