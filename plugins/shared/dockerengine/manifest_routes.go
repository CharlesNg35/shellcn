package dockerengine

import "github.com/charlesng35/shellcn/sdk/plugin"

// route builds one engine route: the ID, audit event and permission all carry
// the engine prefix.
func (e Engine) route(id string, method plugin.Method, path, perm string, risk plugin.RiskLevel) plugin.Route {
	return plugin.Route{ID: e.id(id), Method: method, Path: path, Permission: e.id(perm), Risk: risk, AuditEvent: e.id(id)}
}

func (e Engine) get(id, path, perm string, h plugin.Handler) plugin.Route {
	r := e.route(id, plugin.MethodGet, path, perm, plugin.RiskSafe)
	r.Handle = h
	return r
}

func (e Engine) do(id string, method plugin.Method, path, perm string, risk plugin.RiskLevel, input *plugin.Schema, h plugin.Handler) plugin.Route {
	r := e.route(id, method, path, perm, risk)
	r.Input = input
	r.Handle = h
	return r
}

func (e Engine) critical(r plugin.Route) plugin.Route {
	r.Critical = true
	return r
}

func (e Engine) ws(id, path, perm string, risk plugin.RiskLevel, input *plugin.Schema, h plugin.StreamHandler) plugin.Route {
	r := e.route(id, plugin.MethodWS, path, perm, risk)
	r.Input = input
	r.Stream = h
	return r
}

func (e Engine) networkCreateSchema() *plugin.Schema {
	if e.NetworkCreate != nil {
		return e.NetworkCreate
	}
	return NetworkCreateSchema()
}

// Routes wires every shared engine handler under the engine prefix.
func (e Engine) Routes() []plugin.Route {
	const (
		get    = plugin.MethodGet
		post   = plugin.MethodPost
		put    = plugin.MethodPut
		patch  = plugin.MethodPatch
		del    = plugin.MethodDelete
		safe   = plugin.RiskSafe
		write  = plugin.RiskWrite
		destr  = plugin.RiskDestructive
		privil = plugin.RiskPrivileged
	)
	routes := []plugin.Route{
		e.get("overview.list", "/overview", "containers.read", OverviewList),
		e.ws("overview.metrics", "/overview/metrics", "containers.read", safe, nil, OverviewMetrics),
		e.get("containers.list", "/containers", "containers.read", ListContainers),
		e.get("images.list", "/images", "images.read", ListImages),
		e.get("volumes.list", "/volumes", "volumes.read", ListVolumes),
		e.get("networks.list", "/networks", "networks.read", ListNetworks),
		e.get("compose.list", "/compose", "compose.read", ListCompose),
		e.get("events.list", "/events/recent", "events.read", EventsTimeline),

		e.get("container.overview", "/containers/{id}/overview", "containers.read", ContainerOverview),
		e.get("container.inspect", "/containers/{id}/inspect", "containers.read", InspectContainer),
		e.get("container.processes", "/containers/{id}/processes", "containers.read", ContainerProcesses),
		e.get("container.env", "/containers/{id}/env", "containers.read", ContainerEnv),
		e.get("container.mounts", "/containers/{id}/mounts", "containers.read", ContainerMounts),
		e.do("container.open", get, "/containers/{id}/open", "containers.read", safe, ContainerOpenSchema(e.id("container.open.ports")), ContainerProxyURL),
		e.get("container.open.ports", "/containers/{id}/open/ports", "containers.read", ContainerOpenPorts),
		e.do("container.create", post, "/containers", "containers.write", write, CreateContainerSchema(), CreateContainer),
		e.do("container.start", post, "/containers/{id}/start", "containers.write", write, nil, StartContainer),
		e.do("container.stop", post, "/containers/{id}/stop", "containers.write", write, nil, StopContainer),
		e.do("container.restart", post, "/containers/{id}/restart", "containers.write", write, nil, RestartContainer),
		e.do("container.pause", post, "/containers/{id}/pause", "containers.write", write, nil, PauseContainer),
		e.do("container.unpause", post, "/containers/{id}/unpause", "containers.write", write, nil, UnpauseContainer),
		e.do("container.kill", post, "/containers/{id}/kill", "containers.write", destr, KillContainerSchema(), KillContainer),
		e.do("container.rename", post, "/containers/{id}/rename", "containers.write", write, RenameContainerSchema(), RenameContainer),
		e.do("container.commit", post, "/containers/{id}/commit", "images.write", write, CommitContainerSchema(), CommitContainer),
		e.do("container.redeploy", post, "/containers/{id}/redeploy", "containers.write", destr, RedeployContainerSchema(), RedeployContainer),
		e.do("container.remove", del, "/containers/{id}", "containers.delete", destr, nil, RemoveContainer),
		e.get("containers.prunable", "/containers/prunable", "containers.read", PrunableContainers),
		e.do("containers.prune", post, "/containers/prune", "containers.delete", destr, nil, PruneContainers),

		e.ws("container.logs", "/containers/{id}/logs", "containers.logs", safe, LogsSchema(), LogsStream),
		e.ws("container.exec", "/containers/{id}/exec", "containers.exec", privil, ExecSchema(), ExecStream),
		e.ws("container.stats", "/containers/{id}/stats", "containers.read", safe, nil, ContainerStats),
		e.do("container.files.list", get, "/containers/{id}/files/list/{path}", "containers.exec", safe, nil, ContainerFilesList),
		e.do("container.files.search", get, "/containers/{id}/files/search/{path}", "containers.exec", safe, nil, ContainerFileSearch),
		e.do("container.files.read", get, "/containers/{id}/files/read/{path}", "containers.exec", safe, nil, ContainerFileRead),
		e.do("container.files.download", get, "/containers/{id}/files/download/{path}", "containers.exec", safe, nil, ContainerFileDownload),
		e.do("container.files.write", put, "/containers/{id}/files/write/{path}", "containers.exec", privil, nil, ContainerFileWrite),
		e.do("container.files.upload", post, "/containers/{id}/files/upload/{path}", "containers.exec", privil, ContainerFileUploadSchema(), ContainerFileUpload),
		e.do("container.files.mkdir", post, "/containers/{id}/files/mkdir/{path}", "containers.exec", privil, nil, ContainerFileMkdir),
		e.do("container.files.rename", patch, "/containers/{id}/files/rename/{path}", "containers.exec", privil, nil, ContainerFileRename),
		e.do("container.files.delete", del, "/containers/{id}/files/delete/{path}", "containers.exec", destr, nil, ContainerFileDelete),

		e.get("image.overview", "/images/{id}/overview", "images.read", ImageOverview),
		e.get("image.inspect", "/images/{id}/inspect", "images.read", InspectImage),
		e.get("image.history", "/images/{id}/history", "images.read", ImageHistory),
		e.ws("image.pull", "/images/pull", "images.write", write, ImagePullSchema(), PullImageStream),
		e.do("image.build", post, "/images/build", "images.write", write, ImageBuildSchema(), BuildImage),
		e.do("image.tag", post, "/images/{id}/tag", "images.write", write, ImageTagSchema(), TagImage),
		e.do("image.push", post, "/images/{id}/push", "images.write", write, ImagePushSchema(), PushImage),
		e.do("image.remove", del, "/images/{id}", "images.delete", destr, nil, RemoveImage),
		e.get("images.prunable", "/images/prunable", "images.read", PrunableImages),
		e.do("images.prune", post, "/images/prune", "images.delete", destr, nil, PruneImages),

		e.get("volume.overview", "/volumes/{id}/overview", "volumes.read", VolumeOverview),
		e.get("volume.inspect", "/volumes/{id}/inspect", "volumes.read", InspectVolume),
		e.do("volume.backup", get, "/volumes/{id}/backup", "volumes.read", privil, nil, VolumeBackup),
		e.do("volume.backup.url", get, "/volumes/{id}/backup-url", "volumes.read", privil, nil, VolumeBackupURLFor(e.id("volume.backup"))),
		e.do("volume.create", post, "/volumes/create", "volumes.write", write, VolumeCreateSchema(), CreateVolume),
		e.critical(e.do("volume.remove", del, "/volumes/{id}", "volumes.delete", destr, nil, RemoveVolume)),
		e.get("volumes.prunable", "/volumes/prunable", "volumes.read", PrunableVolumes),
		e.critical(e.do("volumes.prune", post, "/volumes/prune", "volumes.delete", destr, nil, PruneVolumes)),

		e.get("network.overview", "/networks/{id}/overview", "networks.read", NetworkOverview),
		e.get("network.inspect", "/networks/{id}/inspect", "networks.read", InspectNetwork),
		e.get("network.ports", "/networks/ports", "networks.read", NetworkPorts),
		e.get("network.topology", "/networks/topology", "networks.read", NetworkTopology),
		e.do("network.create", post, "/networks/create", "networks.write", write, e.networkCreateSchema(), CreateNetwork),
		e.do("network.connect", post, "/networks/{id}/connect", "networks.write", write, NetworkConnectSchema(e.id("containers.list")), ConnectNetwork),
		e.do("network.disconnect", post, "/networks/{id}/disconnect", "networks.write", write, NetworkDisconnectSchema(e.id("containers.list")), DisconnectNetwork),
		e.do("network.remove", del, "/networks/{id}", "networks.delete", destr, nil, RemoveNetwork),
		e.get("networks.prunable", "/networks/prunable", "networks.read", PrunableNetworks),
		e.do("networks.prune", post, "/networks/prune", "networks.delete", destr, nil, PruneNetworks),

		e.get("compose.overview", "/compose/{project}/overview", "compose.read", ComposeOverview),
		e.get("compose.containers", "/compose/{project}/containers", "compose.read", ComposeContainers),
		e.get("compose.services", "/compose/{project}/services", "compose.read", ComposeServices),
		e.ws("compose.logs", "/compose/{project}/logs", "containers.logs", safe, LogsSchema(), ComposeLogsStream),
		e.do("compose.up", post, "/compose/{project}/up", "compose.write", write, nil, ComposeUp),
		e.do("compose.stop", post, "/compose/{project}/stop", "compose.write", write, nil, ComposeStop),
		e.do("compose.restart", post, "/compose/{project}/restart", "compose.write", write, nil, ComposeRestart),
		e.critical(e.do("compose.down", post, "/compose/{project}/down", "compose.delete", destr, nil, ComposeDown)),

		e.get("system.info", "/system/info", "containers.read", EngineInfo),
		e.get("system.df", "/system/df", "containers.read", DiskUsage),

		e.ws("events.watch", "/events", "events.read", safe, nil, DockerEventStream),
		e.ws("events.object.watch", "/events/object", "events.read", safe, nil, DockerObjectWatch),
		e.ws("events.timeline.watch", "/events/timeline", "events.read", safe, nil, DockerTimelineWatch),
	}
	if e.ComposeEditor {
		apply := e.critical(e.do("compose.apply", post, "/compose/{project}/file", "compose.write", destr, nil, ComposeApply))
		apply.Timeout = composeApplyTimeout
		routes = append(routes, e.do("compose.file", get, "/compose/{project}/file", "compose.write", privil, nil, ComposeFile), apply)
	}
	if e.EngineShell {
		routes = append(routes, e.ws("engine.shell", "/engine/shell", "engine.shell", privil, ExecSchema(), EngineShellStream))
	}
	return append(routes, e.ExtraRoutes...)
}
