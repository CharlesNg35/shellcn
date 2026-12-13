package hostmonitor

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeTool puts an executable script named name first on PATH.
func fakeTool(t *testing.T, name, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestControlRefusesBadRequestsBeforeTouchingTheHost(t *testing.T) {
	l := NewLocal(Options{})
	ctx := context.Background()
	cases := map[string]error{
		"pid 1":         l.SignalProcess(ctx, ProcessSignal{ProcessTarget: ProcessTarget{PID: 1}, Signal: "TERM"}),
		"unknown sig":   l.SignalProcess(ctx, ProcessSignal{ProcessTarget: ProcessTarget{PID: 4242}, Signal: "SEGV"}),
		"agent itself":  l.SignalProcess(ctx, ProcessSignal{ProcessTarget: ProcessTarget{PID: int32(os.Getpid())}, Signal: "TERM"}),
		"nice too high": l.ReniceProcess(ctx, ProcessRenice{ProcessTarget: ProcessTarget{PID: 4242}, Nice: 20}),
		"unit flag":     l.ControlService(ctx, ServiceControl{Unit: "--root=/", Action: "stop"}),
		"unit path":     l.ControlService(ctx, ServiceControl{Unit: "../x", Action: "stop"}),
		"unit action":   l.ControlService(ctx, ServiceControl{Unit: "nginx.service", Action: "mask"}),
	}
	for name, err := range cases {
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
}

func TestReadOnlyAgentRefusesEveryChange(t *testing.T) {
	l := NewLocal(Options{ReadOnly: true, ProcessLimit: 5})
	ctx := context.Background()
	for name, err := range map[string]error{
		"signal":  l.SignalProcess(ctx, ProcessSignal{ProcessTarget: ProcessTarget{PID: 4242}, Signal: "TERM"}),
		"renice":  l.ReniceProcess(ctx, ProcessRenice{ProcessTarget: ProcessTarget{PID: 4242}, Nice: 5}),
		"service": l.ControlService(ctx, ServiceControl{Unit: "nginx.service", Action: "stop"}),
	} {
		if !errors.Is(err, ErrReadOnly) {
			t.Errorf("%s: err = %v, want ErrReadOnly", name, err)
		}
	}
	rows, _ := l.Processes(ctx)
	if len(rows) == 0 || rows[0]["controllable"] != false {
		t.Fatalf("read-only rows must say they cannot be controlled: %v", rows)
	}
}

func TestServiceControlRunsSystemctlAndExplainsItsFailure(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd")
	}
	log := filepath.Join(t.TempDir(), "args")
	fakeTool(t, "systemctl", `echo "$@" >> `+log+`
case "$*" in *missing.service*) echo "Failed to stop missing.service: Unit missing.service not loaded." >&2; exit 5;; esac
case "$*" in *locked.service*) echo "Failed to stop locked.service: Access denied" >&2; exit 1;; esac
`)
	l := NewLocal(Options{})
	ctx := context.Background()
	if err := l.ControlService(ctx, ServiceControl{Unit: "nginx.service", Action: "restart"}); err != nil {
		t.Fatalf("restart: %v", err)
	}
	got, _ := os.ReadFile(log)
	if strings.TrimSpace(string(got)) != "--no-ask-password restart -- nginx.service" {
		t.Fatalf("systemctl args = %q", got)
	}
	err := l.ControlService(ctx, ServiceControl{Unit: "missing.service", Action: "stop"})
	if !errors.Is(err, ErrGone) || !strings.Contains(err.Error(), "not loaded") {
		t.Fatalf("missing unit: %v, want ErrGone with systemctl's reason", err)
	}
	if err := l.ControlService(ctx, ServiceControl{Unit: "locked.service", Action: "stop"}); !errors.Is(err, ErrDenied) {
		t.Fatalf("denied unit: %v, want ErrDenied", err)
	}
}

func TestServicesReportTheirStartupState(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd")
	}
	fakeTool(t, "systemctl", `case "$1" in
list-units) printf 'nginx.service loaded active running A web server\ncron.service loaded inactive dead Cron\n';;
list-unit-files) printf 'nginx.service enabled enabled\ncron.service disabled enabled\n';;
esac
`)
	rows, err := NewLocal(Options{}).Services(context.Background())
	if err != nil || len(rows) != 2 {
		t.Fatalf("services = %v, %v", rows, err)
	}
	if rows[0]["startup"] != "enabled" || rows[1]["startup"] != "disabled" || rows[0]["controllable"] != true {
		t.Fatalf("startup states = %v / %v", rows[0], rows[1])
	}
}

func TestJournalStreamsEntriesFromJournalctl(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("systemd")
	}
	log := filepath.Join(t.TempDir(), "args")
	fakeTool(t, "journalctl", `echo "$@" > `+log+`
echo '{"__REALTIME_TIMESTAMP":"1700000000000000","PRIORITY":"3","_PID":"42","MESSAGE":"boom"}'
echo 'not json'
echo '{"__REALTIME_TIMESTAMP":"1700000001000000","PRIORITY":"6","MESSAGE":[104,105,255]}'
`)
	r, err := NewLocal(Options{}).ServiceJournal(context.Background(), JournalQuery{Unit: "nginx.service", Tail: 50, Since: "2023-11-14T22:13:20Z"})
	if err != nil {
		t.Fatalf("journal: %v", err)
	}
	defer func() { _ = r.Close() }()
	raw, _ := io.ReadAll(r)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("entries = %q", raw)
	}
	var first, second JournalEntry
	_ = json.Unmarshal([]byte(lines[0]), &first)
	_ = json.Unmarshal([]byte(lines[1]), &second)
	if first.Message != "boom" || first.Priority != 3 || first.PID != "42" || first.At != "2023-11-14T22:13:20Z" {
		t.Fatalf("first entry = %+v", first)
	}
	if second.Message != "hi\uFFFD" {
		t.Fatalf("byte-array message = %q", second.Message)
	}
	args, _ := os.ReadFile(log)
	if strings.TrimSpace(string(args)) != "--no-pager -o json -n 50 -u nginx.service --since @1700000000" {
		t.Fatalf("journalctl args = %q", args)
	}
}

func TestDrivesReadSysfsAndSmart(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sysfs")
	}
	sys := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(sys, rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("block/sda/device/model", "Samsung SSD 870")
	write("block/sda/device/vendor", "ATA")
	write("block/sda/device/serial", "S5Y1NX0")
	write("block/sda/size", "1953525168")
	write("block/sda/queue/rotational", "0")
	write("block/sda/removable", "0")
	write("block/loop0/size", "100")
	t.Setenv("HOST_SYS", sys)
	fakeTool(t, "smartctl", `cat <<'J'
{"smart_status":{"passed":true},"temperature":{"current":34},"power_on_time":{"hours":1000},
 "ata_smart_attributes":{"table":[{"id":5,"raw":{"value":7}},{"id":9,"raw":{"value":1000}}]}}
J
exit 4
`)
	rows, err := NewLocal(Options{}).Drives(context.Background())
	if err != nil || len(rows) != 1 {
		t.Fatalf("drives = %v, %v; want sda only (loop0 has no device)", rows, err)
	}
	d := rows[0]
	if d["model"] != "ATA Samsung SSD 870" || d["serial"] != "S5Y1NX0" || d["type"] != "SSD" || d["size"] != uint64(1953525168*512) {
		t.Fatalf("drive = %v", d)
	}
	if d["health"] != "passed" || d["temperature"] != 34.0 || d["reallocated"] != 7.0 || d["powerOnSeconds"] != 3600000.0 {
		t.Fatalf("smart = %v", d)
	}
}

func TestDrivesWithoutSmartctlSaySo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("sysfs")
	}
	sys := t.TempDir()
	_ = os.MkdirAll(filepath.Join(sys, "block/vda/device"), 0o755)
	t.Setenv("HOST_SYS", sys)
	t.Setenv("PATH", t.TempDir())
	rows, _ := NewLocal(Options{}).Drives(context.Background())
	if len(rows) != 1 || rows[0]["health"] != "unavailable" {
		t.Fatalf("drives = %v", rows)
	}
}

func TestCounterRatesArePerSecondAndSkipResets(t *testing.T) {
	c := newCounterRates()
	t0 := time.Unix(1000, 0)
	if got := c.observe(t0, map[string]map[string]uint64{"eth0": {"bytesRecv": 1000, "bytesSent": 500}}); len(got) != 0 {
		t.Fatalf("first reading has no rates: %v", got)
	}
	got := c.observe(t0.Add(2*time.Second), map[string]map[string]uint64{
		"eth0": {"bytesRecv": 5000, "bytesSent": 100},
		"eth1": {"bytesRecv": 1},
	})
	if got["eth0"]["bytesRecv"] != 2000 {
		t.Fatalf("rate = %v, want 2000/s", got["eth0"])
	}
	if _, ok := got["eth0"]["bytesSent"]; ok {
		t.Fatal("a counter that went backwards (reset) must have no rate")
	}
	if _, ok := got["eth1"]; ok {
		t.Fatal("a device new in this reading has no rate yet")
	}
}

func TestFirstDiskIOAndNetworkViewAlreadyHaveRates(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("procfs")
	}
	l := NewLocal(Options{})
	ifaces, _ := l.Networks(context.Background())
	for _, row := range ifaces {
		if row["name"] == "lo" {
			if _, ok := row["recvRate"]; !ok {
				t.Fatalf("loopback on first view has no rate: %v", row)
			}
			return
		}
	}
	t.Skip("no loopback interface")
}

func TestSpeedLabelReadsLikeANIC(t *testing.T) {
	for mbps, want := range map[float64]string{100: "100 Mb/s", 1000: "1 Gb/s", 2500: "2.5 Gb/s", 10000: "10 Gb/s"} {
		if got := speedLabel(mbps); got != want {
			t.Errorf("speedLabel(%v) = %q, want %q", mbps, got, want)
		}
	}
}

func TestStatusThresholds(t *testing.T) {
	for pct, want := range map[float64]string{10: "ok", 84.9: "ok", 85: "warn", 95: "critical"} {
		if got := usageStatus(pct); got != want {
			t.Errorf("usageStatus(%v) = %q, want %q", pct, got, want)
		}
	}
	for _, tc := range []struct {
		temp, high, crit float64
		want             string
	}{{50, 80, 100, "ok"}, {85, 80, 100, "high"}, {100, 80, 100, "critical"}, {120, 0, 0, "ok"}} {
		if got := sensorStatus(tc.temp, tc.high, tc.crit); got != tc.want {
			t.Errorf("sensorStatus(%v) = %q, want %q", tc, got, tc.want)
		}
	}
}

func TestOldAgentAnswerMeansUpgrade(t *testing.T) {
	answer := func(body string) error {
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusNotFound)
		_, _ = rec.WriteString(body)
		resp := rec.Result()
		defer func() { _ = resp.Body.Close() }()
		return decodeAgentError(resp)
	}
	if err := answer("404 page not found\n"); !errors.Is(err, ErrOldAgent) {
		t.Fatalf("plain 404 = %v, want ErrOldAgent", err)
	}
	err := answer(`{"kind":"gone","error":"no such process or unit: process 9 is no longer running"}`)
	if !errors.Is(err, ErrGone) || err.Error() != "no such process or unit: process 9 is no longer running" {
		t.Fatalf("structured 404 = %v", err)
	}
}

func TestProcessRowsCarryParentAndNice(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("no sleep binary")
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	rows, err := NewLocal(Options{ProcessLimit: 5000}).Processes(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row["pid"] == int32(cmd.Process.Pid) {
			if row["ppid"] != int32(os.Getpid()) || row["controllable"] != true {
				t.Fatalf("row = %v; want ppid %d and controllable", row, os.Getpid())
			}
			if _, ok := row["nice"]; !ok {
				t.Fatalf("row has no nice value: %v", row)
			}
			return
		}
	}
	t.Fatalf("spawned process %d not listed", cmd.Process.Pid)
}

func TestContainerFilesystemsSkipPseudoMountsAndRepeats(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("mountinfo")
	}
	parts, err := containerFilesystems(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if pseudoFilesystems[p.Fstype] {
			t.Errorf("%s (%s) is a pseudo filesystem", p.Mountpoint, p.Fstype)
		}
		if !isDir(p.Mountpoint) {
			t.Errorf("%s is not a directory", p.Mountpoint)
		}
		if seen[p.Device] {
			t.Errorf("device %s listed twice", p.Device)
		}
		seen[p.Device] = true
	}
}
