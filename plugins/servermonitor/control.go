package servermonitor

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charlesng35/shellcn/plugins/shared/hostmonitor"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	permSignal  = "server_monitor.processes.signal"
	permRenice  = "server_monitor.processes.renice"
	permService = "server_monitor.services.control"
	permLogs    = "server_monitor.services.logs"
)

func controlRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "server_monitor.process.signal", Method: plugin.MethodPost, Path: "/processes/{pid}/signal/{signal}", Permission: permSignal, Risk: plugin.RiskPrivileged, AuditEvent: "server_monitor.process.signal", Input: plugin.NoInput(), Handle: SignalProcess},
		{ID: "server_monitor.process.send_signal", Method: plugin.MethodPost, Path: "/processes/{pid}/send-signal", Permission: permSignal, Risk: plugin.RiskPrivileged, AuditEvent: "server_monitor.process.signal", Input: signalSchema(), Handle: SignalProcess},
		{ID: "server_monitor.process.renice", Method: plugin.MethodPost, Path: "/processes/{pid}/renice", Permission: permRenice, Risk: plugin.RiskWrite, AuditEvent: "server_monitor.process.renice", Input: reniceSchema(lowerNice), Handle: reniceIn(lowerNice)},
		// A negative nice value takes CPU time from everything else on the host,
		// so raising a priority is privileged, like ending a process.
		{ID: "server_monitor.process.raise_priority", Method: plugin.MethodPost, Path: "/processes/{pid}/raise-priority", Permission: permRenice, Risk: plugin.RiskPrivileged, AuditEvent: "server_monitor.process.renice", Input: reniceSchema(raiseNice), Handle: reniceIn(raiseNice)},
		{ID: "server_monitor.service.change", Method: plugin.MethodPost, Path: "/services/change", Permission: permService, Risk: plugin.RiskWrite, AuditEvent: "server_monitor.service.control", Handle: serviceControl(hostmonitor.ServiceStartActions)},
		{ID: "server_monitor.service.interrupt", Method: plugin.MethodPost, Path: "/services/interrupt", Permission: permService, Risk: plugin.RiskPrivileged, AuditEvent: "server_monitor.service.control", Handle: serviceControl(hostmonitor.ServiceStopActions)},
		{ID: "server_monitor.service.journal", Method: plugin.MethodWS, Path: "/services/journal", Permission: permLogs, Risk: plugin.RiskSafe, AuditEvent: "server_monitor.service.journal", Stream: ServiceJournal},
	}
}

func signalSchema() *plugin.Schema {
	options := make([]plugin.Option, 0, len(hostmonitor.Signals))
	for _, name := range hostmonitor.Signals {
		options = append(options, plugin.Option{Label: signalLabels[name], Value: name})
	}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Signal", Fields: []plugin.Field{
		{Key: "signal", Label: "Signal", Type: plugin.FieldSelect, Required: true, Default: "TERM", Options: options, Help: "TERM asks the process to exit; KILL ends it at once without cleanup."},
	}}}}
}

var signalLabels = map[string]string{
	"TERM": "SIGTERM: ask to exit",
	"KILL": "SIGKILL: end immediately",
	"HUP":  "SIGHUP: hang up / reload",
	"INT":  "SIGINT: interrupt",
	"QUIT": "SIGQUIT: quit and dump core",
	"STOP": "SIGSTOP: pause",
	"CONT": "SIGCONT: resume",
	"USR1": "SIGUSR1: user-defined 1",
	"USR2": "SIGUSR2: user-defined 2",
}

// niceRange is the nice values one renice route accepts.
type niceRange struct {
	min, max int
	start    string
	help     string
}

var (
	lowerNice = niceRange{0, hostmonitor.MaxNice, "10", "From 0 (normal) to 19 (lowest priority). Use Raise above normal for a negative value."}
	raiseNice = niceRange{hostmonitor.MinNice, -1, "-5", "From -20 (highest priority) to -1. The process takes CPU time from everything else on the host, and the agent must run as root."}
)

func reniceSchema(r niceRange) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Priority", Fields: []plugin.Field{
		{
			Key: "nice", Label: "Nice value", Type: plugin.FieldStepper, Required: true, Default: r.start, Step: 1,
			Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: r.min}, {Type: plugin.ValidatorMax, Value: r.max}},
			Help:       r.help,
		},
	}}}}
}

func controller(rc *plugin.RequestContext) (hostmonitor.Controller, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	c, ok := s.backend.(hostmonitor.Controller)
	if !ok {
		return nil, plugin.Explain(plugin.ErrNotSupported, "this host monitor cannot change the host")
	}
	return c, nil
}

func processTarget(rc *plugin.RequestContext) (hostmonitor.ProcessTarget, error) {
	pid, err := strconv.ParseInt(strings.TrimSpace(rc.Param("pid")), 10, 32)
	if err != nil || pid <= 0 {
		return hostmonitor.ProcessTarget{}, plugin.Explain(plugin.ErrInvalidInput, "pid must be a positive number")
	}
	started := strings.TrimSpace(rc.ParamOrQuery("startedAt"))
	if started == "" {
		return hostmonitor.ProcessTarget{}, plugin.Explain(plugin.ErrInvalidInput, "Process %d has no known start time, so a reused PID could not be told apart; nothing was sent.", pid)
	}
	return hostmonitor.ProcessTarget{PID: int32(pid), StartedAt: started}, nil
}

func SignalProcess(rc *plugin.RequestContext) (any, error) {
	c, err := controller(rc)
	if err != nil {
		return nil, err
	}
	target, err := processTarget(rc)
	if err != nil {
		return nil, err
	}
	// The fixed-signal route (terminate, kill) names it in the path; the
	// send-signal route takes the user's pick in the body.
	signal := strings.TrimSpace(rc.Param("signal"))
	if signal == "" {
		var body struct {
			Signal string `json:"signal"`
		}
		if err := rc.Bind(&body); err != nil {
			return nil, err
		}
		signal = body.Signal
	}
	if err := c.SignalProcess(rc.Ctx, hostmonitor.ProcessSignal{ProcessTarget: target, Signal: signal}); err != nil {
		return nil, hostErr(err)
	}
	return plugin.TableRow{"ok": true}, nil
}

// reniceIn sets a nice value within r, so the write route can never raise a
// priority even if its schema were bypassed.
func reniceIn(r niceRange) plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) { return reniceProcess(rc, r) }
}

func reniceProcess(rc *plugin.RequestContext, r niceRange) (any, error) {
	c, err := controller(rc)
	if err != nil {
		return nil, err
	}
	target, err := processTarget(rc)
	if err != nil {
		return nil, err
	}
	var body struct {
		Nice json.Number `json:"nice"`
	}
	if err := rc.Bind(&body); err != nil {
		return nil, err
	}
	nice, err := strconv.Atoi(body.Nice.String())
	if err != nil || nice < r.min || nice > r.max {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "nice must be a whole number from %d to %d", r.min, r.max)
	}
	if err := c.ReniceProcess(rc.Ctx, hostmonitor.ProcessRenice{ProcessTarget: target, Nice: nice}); err != nil {
		return nil, hostErr(err)
	}
	return plugin.TableRow{"ok": true}, nil
}

// serviceControl serves one risk class of service actions: a route only
// accepts the actions of its class, so a write-level grant cannot stop a
// service.
func serviceControl(allowed []string) plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) {
		c, err := controller(rc)
		if err != nil {
			return nil, err
		}
		var body struct {
			Action string `json:"action"`
		}
		if err := rc.Bind(&body); err != nil {
			return nil, err
		}
		if !slices.Contains(allowed, body.Action) {
			return nil, plugin.Explain(plugin.ErrInvalidInput, "action must be one of %s", strings.Join(allowed, ", "))
		}
		unit := strings.TrimSpace(rc.ParamOrQuery("unit"))
		if err := c.ControlService(rc.Ctx, hostmonitor.ServiceControl{Unit: unit, Action: body.Action}); err != nil {
			return nil, hostErr(err)
		}
		return plugin.TableRow{"ok": true}, nil
	}
}

// ServiceJournal streams a unit's journal to the log viewer.
func ServiceJournal(rc *plugin.RequestContext, client plugin.ClientStream) error {
	c, err := controller(rc)
	if err != nil {
		return err
	}
	window, err := plugin.ParseLogWindow(rc, time.Now(), 200)
	if err != nil {
		return err
	}
	q := hostmonitor.JournalQuery{
		Unit:   strings.TrimSpace(rc.ParamOrQuery("unit")),
		Tail:   window.Tail,
		Follow: rc.ParamOrQuery("follow") != "false",
	}
	if q.Tail == 0 {
		q.Tail = plugin.MaxLogTail
	}
	if !window.Since.IsZero() {
		q.Since = window.Since.UTC().Format(time.RFC3339Nano)
	}
	stream, err := c.ServiceJournal(rc.Ctx, q)
	if err != nil {
		return hostErr(err)
	}
	defer func() { _ = stream.Close() }()
	plugin.Go("server journal close", func() {
		<-client.Context().Done()
		_ = stream.Close()
	})
	scanner := bufio.NewScanner(stream)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		var entry hostmonitor.JournalEntry
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		if err := plugin.WriteLogLine(client, journalLine(entry)); err != nil {
			return nil
		}
	}
	return nil
}

func journalLine(e hostmonitor.JournalEntry) plugin.LogLine {
	line := plugin.LogLine{Text: e.Message}
	if at, err := time.Parse(time.RFC3339Nano, e.At); err == nil {
		line.At = at
	}
	if level := journalLevels[e.Priority]; level != "" {
		line.Text = level + " " + line.Text
	}
	return line
}

// journalLevels names syslog priorities the way the log viewer colours them;
// info and debug lines stay unprefixed.
var journalLevels = map[int]string{0: "EMERG", 1: "ALERT", 2: "CRIT", 3: "ERROR", 4: "WARN", 5: "NOTICE"}

// hostErr maps an agent's answer to the error the user sees.
func hostErr(err error) error {
	reason := func(kind error) string {
		return strings.TrimPrefix(err.Error(), kind.Error()+": ")
	}
	switch {
	case errors.Is(err, hostmonitor.ErrInvalid):
		return plugin.Explain(plugin.ErrInvalidInput, "%s", reason(hostmonitor.ErrInvalid))
	case errors.Is(err, hostmonitor.ErrGone):
		return plugin.Explain(plugin.ErrNotFound, "%s", reason(hostmonitor.ErrGone))
	case errors.Is(err, hostmonitor.ErrDenied):
		return plugin.Explain(plugin.ErrForbidden, "%s", reason(hostmonitor.ErrDenied))
	case errors.Is(err, hostmonitor.ErrReadOnly):
		return plugin.Explain(plugin.ErrForbidden, "The agent on this host was started read-only, so it only reports.")
	case errors.Is(err, hostmonitor.ErrUnsupported):
		return plugin.Explain(plugin.ErrNotSupported, "%s", reason(hostmonitor.ErrUnsupported))
	case errors.Is(err, hostmonitor.ErrOldAgent):
		return plugin.Explain(plugin.ErrNotSupported, "The agent on this host is too old for this; upgrade the agent.")
	case errors.Is(err, hostmonitor.ErrFailed):
		return plugin.Explain(plugin.ErrConflict, "%s", reason(hostmonitor.ErrFailed))
	default:
		return fmt.Errorf("%w: host monitor agent: %v", plugin.ErrUnavailable, err) //nolint:errorlint // an unclassified agent failure is unavailable, whatever its cause carries
	}
}
