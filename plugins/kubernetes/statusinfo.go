package kubernetes

import (
	"fmt"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

var (
	containerStateSeverities = map[string]plugin.Severity{
		"running": plugin.SeveritySuccess, "completed": plugin.SeverityInfo,
		"waiting": plugin.SeverityWarn, "containercreating": plugin.SeverityWarn, "podinitializing": plugin.SeverityWarn,
		"crashloopbackoff": plugin.SeverityDanger, "imagepullbackoff": plugin.SeverityDanger, "errimagepull": plugin.SeverityDanger,
		"error": plugin.SeverityDanger, "oomkilled": plugin.SeverityDanger, "createcontainerconfigerror": plugin.SeverityDanger,
		"terminated": plugin.SeverityWarn,
	}
	conditionSeverities = map[string]plugin.Severity{"healthy": plugin.SeveritySuccess, "unhealthy": plugin.SeverityDanger, "unknown": plugin.SeverityWarn}
)

// PodContainerStatus is the per-container view of a pod (kubectl describe's
// Containers section): image, state, readiness, restarts and the reason the
// previous instance ended.
func PodContainerStatus(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	ns, name := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return nil, err
	}
	if err := validateName(name); err != nil {
		return nil, err
	}
	k, _ := kindByName("pod")
	o, err := s.Dynamic().Resource(k.gvr).Namespace(ns).Get(rc.Ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	return pageRows(rc, containerRows(o.Object))
}

func containerRows(o obj) []Row {
	var rows []Row
	for _, group := range []struct{ spec, status, typ string }{
		{"initContainers", "initContainerStatuses", "init"},
		{"containers", "containerStatuses", "app"},
		{"ephemeralContainers", "ephemeralContainerStatuses", "ephemeral"},
	} {
		statuses := map[string]obj{}
		for _, st := range slice(o, "status", group.status) {
			if m, ok := st.(obj); ok {
				statuses[str(m, "name")] = m
			}
		}
		for _, c := range slice(o, "spec", group.spec) {
			cm, ok := c.(obj)
			if !ok {
				continue
			}
			st := statuses[str(cm, "name")]
			state, _, since := containerState(mapField(st, "state"))
			state = orDefault(state, "Waiting")
			last, lastExit, _ := containerState(mapField(st, "lastState"))
			if lastExit != "" {
				last += " (" + lastExit + ")"
			}
			rows = append(rows, Row{
				"name":      str(cm, "name"),
				"type":      group.typ,
				"image":     str(cm, "image"),
				"state":     state,
				"ready":     boolField(st, "ready"),
				"restarts":  i64(st, "restartCount"),
				"since":     since,
				"lastState": last,
				"ports":     containerPorts(cm),
				"cpu":       resourcePair(cm, "cpu"),
				"memory":    resourcePair(cm, "memory"),
			})
		}
	}
	return rows
}

// containerState renders a ContainerState as its reason ("Running",
// "CrashLoopBackOff", "OOMKilled"), the exit code of a terminated container and
// the time it entered that state.
func containerState(state map[string]any) (reason, exit, since string) {
	if len(state) == 0 {
		return "", "", ""
	}
	if m, ok := state["running"].(obj); ok {
		return "Running", "", str(m, "startedAt")
	}
	if m, ok := state["waiting"].(obj); ok {
		return orDefault(str(m, "reason"), "Waiting"), "", ""
	}
	if m, ok := state["terminated"].(obj); ok {
		return orDefault(str(m, "reason"), "Terminated"), fmt.Sprintf("exit %d", i64(m, "exitCode")), str(m, "finishedAt")
	}
	return "", "", ""
}

func containerPorts(c obj) string {
	var out []string
	for _, p := range slice(c, "ports") {
		pm, ok := p.(obj)
		if !ok {
			continue
		}
		port := fmt.Sprintf("%d/%s", i64(pm, "containerPort"), strings.ToLower(orDefault(str(pm, "protocol"), "TCP")))
		if n := str(pm, "name"); n != "" {
			port = n + ":" + port
		}
		out = append(out, port)
	}
	return joinStrings(out)
}

// resourcePair renders "request / limit" for one resource, "—" for an unset side.
func resourcePair(c obj, res string) string {
	req := str(c, "resources", "requests", res)
	lim := str(c, "resources", "limits", res)
	if req == "" && lim == "" {
		return ""
	}
	return orDefault(req, "—") + " / " + orDefault(lim, "—")
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func podContainersTab() plugin.Panel {
	return plugin.Panel{
		Key: "containers", Label: "Containers", Icon: plugin.Lucide("boxes"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "kubernetes.pod.container.status", Params: podRefParams(nil)},
		Config: plugin.TableConfig{
			Columns: []plugin.Column{
				col("name", "Name"), col("type", "Type", badge),
				col("state", "State", statusBadge(containerStateSeverities)),
				col("ready", "Ready", boolCol), col("restarts", "Restarts", num),
				col("lastState", "Last state", notSort),
				col("since", "Since", func(c *plugin.Column) { c.Type = plugin.ColumnRelativeTime }),
				col("image", "Image"), col("ports", "Ports", notSort),
				col("cpu", "CPU req / limit", notSort), col("memory", "Memory req / limit", notSort),
			},
			RefreshIntervalMs: 5000,
			EmptyText:         "This pod declares no containers.",
		},
	}
}

// NodeConditions lists a node's conditions with a health verdict: Ready must
// be True, every pressure/unavailable condition False.
func NodeConditions(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	name := rc.Param("name")
	if err := validateName(name); err != nil {
		return nil, err
	}
	k, _ := kindByName("node")
	o, err := s.Dynamic().Resource(k.gvr).Get(rc.Ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, apiErr(err)
	}
	return pageRows(rc, conditionRows(o.Object))
}

func conditionRows(o obj) []Row {
	rows := []Row{}
	for _, c := range slice(o, "status", "conditions") {
		cm, ok := c.(obj)
		if !ok {
			continue
		}
		typ, status := str(cm, "type"), str(cm, "status")
		health := "Unhealthy"
		switch {
		case status == "Unknown":
			health = "Unknown"
		case (typ == "Ready") == (status == "True"):
			health = "Healthy"
		}
		rows = append(rows, Row{
			"type": typ, "status": status, "health": health,
			"reason": str(cm, "reason"), "message": str(cm, "message"),
			"lastTransition": str(cm, "lastTransitionTime"), "lastHeartbeat": str(cm, "lastHeartbeatTime"),
		})
	}
	return rows
}

func nodeConditionsTab() plugin.Panel {
	rel := func(c *plugin.Column) { c.Type = plugin.ColumnRelativeTime }
	return plugin.Panel{
		Key: "conditions", Label: "Conditions", Icon: plugin.Lucide("heart-pulse"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "kubernetes.node.conditions", Params: map[string]string{"name": "${resource.name}"}},
		Config: plugin.TableConfig{
			Columns: []plugin.Column{
				col("type", "Condition"), col("health", "Health", statusBadge(conditionSeverities)), col("status", "Status"),
				col("reason", "Reason"), col("message", "Message", notSort),
				col("lastTransition", "Changed", rel), col("lastHeartbeat", "Heartbeat", rel),
			},
			RefreshIntervalMs: 10000,
			EmptyText:         "The node reports no conditions.",
		},
	}
}

// nodeTaints renders taints as kubectl prints them: key=value:Effect.
func nodeTaints(o obj) string {
	var out []string
	for _, t := range slice(o, "spec", "taints") {
		tm, ok := t.(obj)
		if !ok {
			continue
		}
		taint := str(tm, "key")
		if v := str(tm, "value"); v != "" {
			taint += "=" + v
		}
		out = append(out, taint+":"+str(tm, "effect"))
	}
	return joinStrings(out)
}

func nodeAddress(o obj, typ string) string {
	for _, a := range slice(o, "status", "addresses") {
		if am, ok := a.(obj); ok && str(am, "type") == typ {
			return str(am, "address")
		}
	}
	return ""
}
