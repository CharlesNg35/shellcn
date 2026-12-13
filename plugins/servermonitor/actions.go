package servermonitor

import "github.com/charlesng35/shellcn/sdk/plugin"

const (
	actTerminate      = "server_monitor.process.terminate"
	actKill           = "server_monitor.process.kill"
	actSendSignal     = "server_monitor.process.send_signal"
	actRenice         = "server_monitor.process.renice"
	actRaisePriority  = "server_monitor.process.raise_priority"
	actServiceStart   = "server_monitor.service.start"
	actServiceStop    = "server_monitor.service.stop"
	actServiceRestart = "server_monitor.service.restart"
	actServiceReload  = "server_monitor.service.reload"
	actServiceEnable  = "server_monitor.service.enable"
	actServiceDisable = "server_monitor.service.disable"
	actServiceLogs    = "server_monitor.service.logs"
)

func actions() []plugin.Action {
	return append(processActions(), serviceActions()...)
}

// controllable gates host actions on the agent: a read-only agent marks its
// rows so the buttons are disabled rather than failing on click.
var controllable = plugin.Rule{Field: "controllable", Op: plugin.OpEq, Value: true}

func when(rules ...plugin.Rule) *plugin.Condition {
	return &plugin.Condition{AllOf: rules}
}

var processNoun = &plugin.Noun{One: "process", Other: "processes"}

func processActions() []plugin.Action {
	// The start time travels with the PID, so a process that exited and whose
	// PID was reused is never the one signalled.
	params := map[string]string{"pid": "${record.pid}", "startedAt": "${record.createdAt}"}
	withSignal := func(signal string) map[string]string {
		out := map[string]string{"signal": signal}
		for k, v := range params {
			out[k] = v
		}
		return out
	}
	target := "${record.name} (PID ${record.pid})"
	return []plugin.Action{
		{
			ID: actTerminate, Label: "Terminate", Icon: plugin.Lucide("square"), RouteID: "server_monitor.process.signal",
			Params: withSignal("TERM"), Target: target, ConfirmPhrase: "${record.pid}",
			Confirm: true, ConfirmText: "Each process is sent SIGTERM and may save its work before it exits.",
			ConfirmTextOne: "The process is sent SIGTERM and may save its work before it exits.",
			Bulk:           true, Noun: processNoun, EnabledWhen: when(controllable),
		},
		{
			ID: actKill, Label: "Kill", Icon: plugin.Lucide("octagon-x"), RouteID: "server_monitor.process.signal",
			Params: withSignal("KILL"), Target: target, ConfirmPhrase: "${record.pid}",
			Confirm: true, ConfirmText: "Each process is sent SIGKILL and ends at once, without saving its work or cleaning up.",
			ConfirmTextOne: "The process is sent SIGKILL and ends at once, without saving its work or cleaning up.",
			Bulk:           true, Noun: processNoun, EnabledWhen: when(controllable),
		},
		{
			ID: actSendSignal, Label: "Send signal", Icon: plugin.Lucide("radio"), RouteID: "server_monitor.process.send_signal",
			Params: params, Target: target, ConfirmPhrase: "${record.pid}", EnabledWhen: when(controllable),
			Confirm: true, ConfirmText: "Most signals end or pause the process; check what it does with the one you pick.",
		},
		{
			ID: actRenice, Label: "Change priority", Icon: plugin.Lucide("gauge"), RouteID: "server_monitor.process.renice",
			Params: params, Target: target, EnabledWhen: when(controllable),
		},
		{
			ID: actRaisePriority, Label: "Raise above normal", Icon: plugin.Lucide("trending-up"), RouteID: "server_monitor.process.raise_priority",
			Params: params, Target: target, ConfirmPhrase: "${record.pid}", EnabledWhen: when(controllable),
			Confirm: true, ConfirmText: "A negative nice value lets the process take CPU time from everything else on the host.",
		},
	}
}

var serviceNoun = &plugin.Noun{One: "service", Other: "services"}

func serviceActions() []plugin.Action {
	params := map[string]string{"unit": "${record.unit}"}
	target := "${record.unit}"
	running := plugin.Rule{Field: "active", Op: plugin.OpIn, Value: []string{"active", "running", "reloading", "activating"}}
	stopped := plugin.Rule{Field: "active", Op: plugin.OpNin, Value: []string{"active", "running", "reloading", "activating"}}
	control := func(id, label, icon, route, action string, enabled *plugin.Condition) plugin.Action {
		return plugin.Action{
			ID: id, Label: label, Icon: plugin.Lucide(icon), RouteID: route,
			Params: params, Body: map[string]any{"action": action}, Target: target, ConfirmPhrase: target,
			Noun: serviceNoun, EnabledWhen: enabled,
		}
	}
	start := control(actServiceStart, "Start", "play", "server_monitor.service.change", "start", when(controllable, stopped))
	start.Bulk = true
	reload := control(actServiceReload, "Reload", "refresh-cw", "server_monitor.service.change", "reload", when(controllable, running))
	enable := control(actServiceEnable, "Enable at boot", "power", "server_monitor.service.change", "enable", when(controllable))
	enable.Verb = "Enable at boot"

	stop := control(actServiceStop, "Stop", "square", "server_monitor.service.interrupt", "stop", when(controllable, running))
	stop.Bulk, stop.Confirm = true, true
	stop.ConfirmText = "The services stop, and whatever depends on them loses them until they are started again."
	stop.ConfirmTextOne = "The service stops, and whatever depends on it loses it until it is started again."
	restart := control(actServiceRestart, "Restart", "rotate-cw", "server_monitor.service.interrupt", "restart", when(controllable))
	restart.Bulk, restart.Confirm = true, true
	restart.ConfirmText = "The services stop and start again; their open connections are dropped."
	restart.ConfirmTextOne = "The service stops and starts again; its open connections are dropped."
	disable := control(actServiceDisable, "Disable at boot", "power-off", "server_monitor.service.interrupt", "disable", when(controllable))
	disable.Confirm, disable.Verb = true, "Disable at boot"
	disable.ConfirmText = "The service no longer starts when the host boots. It keeps running until it is stopped."

	logs := plugin.Action{
		ID: actServiceLogs, Label: "Logs", Icon: plugin.Lucide("scroll-text"), RouteID: "server_monitor.service.journal",
		Params: map[string]string{"unit": "${record.unit}", "tail": "200", "follow": "true"}, Target: target,
		Open: plugin.OpenDock, Panel: plugin.PanelLogStream, Config: plugin.LogStreamConfig{Since: true, Tail: true},
	}
	return []plugin.Action{start, stop, restart, reload, enable, disable, logs}
}
