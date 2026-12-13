package podman

import "github.com/charlesng35/shellcn/sdk/plugin"

// podRoutes are the Podman-native (libpod) pod routes; everything else comes
// from the shared engine.
func podRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "podman.pods.list", Method: plugin.MethodGet, Path: "/pods", Permission: "podman.pods.read", Risk: plugin.RiskSafe, AuditEvent: "podman.pods.list", Handle: listPods},
		{ID: "podman.pod.overview", Method: plugin.MethodGet, Path: "/pods/{id}/overview", Permission: "podman.pods.read", Risk: plugin.RiskSafe, AuditEvent: "podman.pod.overview", Handle: podOverview},
		{ID: "podman.pod.containers", Method: plugin.MethodGet, Path: "/pods/{id}/containers", Permission: "podman.pods.read", Risk: plugin.RiskSafe, AuditEvent: "podman.pod.containers", Handle: podContainers},
		{ID: "podman.pod.inspect", Method: plugin.MethodGet, Path: "/pods/{id}/inspect", Permission: "podman.pods.read", Risk: plugin.RiskSafe, AuditEvent: "podman.pod.inspect", Handle: podInspect},
		{ID: "podman.pod.start", Method: plugin.MethodPost, Path: "/pods/{id}/start", Permission: "podman.pods.write", Risk: plugin.RiskWrite, AuditEvent: "podman.pod.start", Handle: startPod},
		{ID: "podman.pod.stop", Method: plugin.MethodPost, Path: "/pods/{id}/stop", Permission: "podman.pods.write", Risk: plugin.RiskWrite, AuditEvent: "podman.pod.stop", Handle: stopPod},
		{ID: "podman.pod.restart", Method: plugin.MethodPost, Path: "/pods/{id}/restart", Permission: "podman.pods.write", Risk: plugin.RiskWrite, AuditEvent: "podman.pod.restart", Handle: restartPod},
		{ID: "podman.pod.remove", Method: plugin.MethodDelete, Path: "/pods/{id}", Permission: "podman.pods.delete", Risk: plugin.RiskDestructive, AuditEvent: "podman.pod.remove", Handle: removePod},
	}
}
