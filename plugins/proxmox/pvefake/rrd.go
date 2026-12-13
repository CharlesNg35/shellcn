package pvefake

import (
	"net/http"
	"strconv"
	"time"
)

// RRDStep is the resolution PVE serves for timeframe=hour.
const RRDStep = time.Minute

// rrdRows is how many slots PVE returns for an hour: a little over 60.
const rrdRows = 70

// rrdSlots lists the slot times of an hour of RRD data, oldest first. The
// newest slot is the minute still in progress, which PVE returns with no
// values, as it does for any slot it has no sample for.
func rrdSlots(now time.Time) []time.Time {
	last := now.Truncate(RRDStep)
	slots := make([]time.Time, rrdRows)
	for i := range slots {
		slots[i] = last.Add(-time.Duration(rrdRows-1-i) * RRDStep)
	}
	return slots
}

func (s *Server) nodeRRD(w http.ResponseWriter, _ *http.Request) {
	slots := rrdSlots(s.now())
	rows := make([]map[string]any, 0, len(slots))
	for i, t := range slots {
		row := map[string]any{"time": t.Unix()}
		if i < len(slots)-1 {
			row["cpu"], row["maxcpu"] = s.nodeCPU(t), 4
			row["memused"], row["memtotal"] = s.nodeMem(t), 4*gib
			row["netin"], row["netout"] = at(t, netInWave)*1.4, at(t, netOut)*1.6
			row["iowait"], row["loadavg"] = 0.01, 0.4
		}
		rows = append(rows, row)
	}
	Write(w, rows)
}

func (s *Server) guestRRD(w http.ResponseWriter, r *http.Request) {
	g, ok := findGuest(r.PathValue("kind"), r.PathValue("vmid"))
	if !ok || g.template {
		Write(w, []any{})
		return
	}
	slots := rrdSlots(s.now())
	rows := make([]map[string]any, 0, len(slots))
	for i, t := range slots {
		row := map[string]any{"time": t.Unix()}
		if i < len(slots)-1 {
			row["maxcpu"], row["maxmem"], row["cpu"], row["mem"] = g.cpus, g.maxmem, 0.0, 0
			row["netin"], row["netout"], row["diskread"], row["diskwrite"] = 0.0, 0.0, 0.0, 0.0
			if g.running() {
				row["cpu"], row["mem"] = at(t, cpuWave), g.mem
				row["netin"], row["netout"] = at(t, netInWave), at(t, netOut)
				row["diskread"], row["diskwrite"] = at(t, diskRead), at(t, diskWrite)
			}
		}
		rows = append(rows, row)
	}
	Write(w, rows)
}

func itoa(n int) string { return strconv.Itoa(n) }
