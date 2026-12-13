package dockerengine

import "github.com/charlesng35/shellcn/sdk/plugin"

// Engine describes one Docker-API engine plugin (docker, podman). Both speak the
// same daemon API, so they declare the same tree, resources, actions, routes and
// streams under their own route-ID prefix; a plugin adds only what is native to
// its engine (Podman pods) through the Extra fields.
type Engine struct {
	// Prefix namespaces every route, action, stream and permission ("docker").
	Prefix string
	// Title names the engine in labels ("Docker").
	Title string
	// EngineShell offers a daemon shell in a helper container with the socket
	// mounted.
	EngineShell bool
	// ComposeEditor offers editing a Compose project's file on the host, then
	// validating and deploying it, through a helper container on the socket.
	ComposeEditor bool
	// StartStates and StopStates are the container states the Start and
	// Stop/Restart/Kill actions are offered in.
	StartStates []string
	StopStates  []string
	// NetworkCreate is the network create form; drivers differ per engine.
	NetworkCreate *plugin.Schema

	ExtraTree      []plugin.TreeGroup
	ExtraResources []plugin.ResourceType
	ExtraActions   []plugin.Action
	ExtraRoutes    []plugin.Route
}

func (e Engine) id(suffix string) string { return e.Prefix + "." + suffix }

func uidParams() map[string]string { return map[string]string{"id": "${resource.uid}"} }

// Tree is the sidebar: overview, containers, engine extras, then the shared
// object kinds.
func (e Engine) Tree() []plugin.TreeGroup {
	groups := []plugin.TreeGroup{
		{Key: "overview", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Ref: OverviewRef()},
		{Key: "containers", Label: "Containers", Icon: plugin.Lucide("box"), ResourceKind: "container"},
	}
	groups = append(groups, e.ExtraTree...)
	return append(groups,
		plugin.TreeGroup{Key: "compose", Label: "Compose", Icon: plugin.Lucide("workflow"), ResourceKind: "compose"},
		plugin.TreeGroup{Key: "images", Label: "Images", Icon: plugin.Lucide("layers"), ResourceKind: "image"},
		plugin.TreeGroup{Key: "volumes", Label: "Volumes", Icon: plugin.Lucide("database"), ResourceKind: "volume"},
		plugin.TreeGroup{Key: "networks", Label: "Networks", Icon: plugin.Lucide("globe"), ResourceKind: "network"},
	)
}

// HeaderActions lists the connection-header actions.
func (e Engine) HeaderActions() []string {
	if e.EngineShell {
		return []string{e.id("engine.shell")}
	}
	return nil
}

func (e Engine) Resources() []plugin.ResourceType {
	out := []plugin.ResourceType{
		e.overviewResource(),
		e.containerResource(),
	}
	out = append(out, e.ExtraResources...)
	return append(out,
		e.composeResource(),
		e.imageResource(),
		e.volumeResource(),
		e.networkResource(),
	)
}

func (e Engine) Streams() []plugin.Stream {
	streams := []plugin.Stream{
		{ID: e.id("overview.metrics"), Kind: plugin.StreamMetrics, RouteID: e.id("overview.metrics")},
		{ID: e.id("container.logs"), Kind: plugin.StreamLogs, RouteID: e.id("container.logs")},
		{ID: e.id("compose.logs"), Kind: plugin.StreamLogs, RouteID: e.id("compose.logs")},
		{ID: e.id("container.exec"), Kind: plugin.StreamTerminal, RouteID: e.id("container.exec")},
		{ID: e.id("container.stats"), Kind: plugin.StreamMetrics, RouteID: e.id("container.stats")},
		{ID: e.id("image.pull"), Kind: plugin.StreamTask, RouteID: e.id("image.pull")},
		{ID: e.id("events.watch"), Kind: plugin.StreamResource, RouteID: e.id("events.watch")},
		{ID: e.id("events.object.watch"), Kind: plugin.StreamResource, RouteID: e.id("events.object.watch")},
		{ID: e.id("events.timeline.watch"), Kind: plugin.StreamResource, RouteID: e.id("events.timeline.watch")},
	}
	if e.EngineShell {
		streams = append(streams, plugin.Stream{ID: e.id("engine.shell"), Kind: plugin.StreamTerminal, RouteID: e.id("engine.shell")})
	}
	return streams
}

func (e Engine) Recording() []plugin.RecordingCapability {
	ids := []string{e.id("container.exec")}
	if e.EngineShell {
		ids = append(ids, e.id("engine.shell"))
	}
	return []plugin.RecordingCapability{{
		Class: plugin.RecordingTerminal, Formats: []plugin.RecordingFormat{plugin.FormatAsciicastV2},
		StreamIDs: ids, Authoritative: true,
	}}
}

func inspectDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{RawToggle: true}
}

func (e Engine) listWatch(kind string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: e.id("events.watch"), Method: plugin.MethodWS, Params: map[string]string{"kind": kind}}
}

func (e Engine) watchedObject(cfg plugin.ObjectDetailConfig, kind string) plugin.ObjectDetailConfig {
	cfg.Watch = &plugin.DataSource{RouteID: e.id("events.object.watch"), Method: plugin.MethodWS, Params: map[string]string{"kind": kind, "id": "${resource.uid}"}}
	return cfg
}

func (e Engine) source(routeSuffix string, params map[string]string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: e.id(routeSuffix), Params: params}
}

func (e Engine) overviewTab(kind string, cfg plugin.ObjectDetailConfig, params map[string]string) plugin.Panel {
	return plugin.Panel{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: e.source(kind+".overview", params), Config: e.watchedObject(cfg, kind)}
}

func (e Engine) inspectTab(kind string) plugin.Panel {
	return plugin.Panel{Key: "inspect", Label: "Inspect", Icon: plugin.Lucide("code"), Type: plugin.PanelObjectDetail, Source: e.source(kind+".inspect", uidParams()), Config: inspectDetailConfig()}
}

func (e Engine) overviewResource() plugin.ResourceType {
	dash := plugin.DashboardConfig{Cells: []plugin.Panel{
		{Key: "stats", Label: "Environment", Type: plugin.PanelMetrics, Span: 2, Source: &plugin.DataSource{RouteID: e.id("overview.metrics"), Method: plugin.MethodWS}, Config: OverviewMetricsConfig()},
		{Key: "engine", Label: e.Title + " engine", Type: plugin.PanelObjectDetail, Span: 2, Source: e.source("system.info", nil), Config: EngineInfoDetailConfig()},
		{Key: "disk", Label: "Disk usage", Type: plugin.PanelTable, Span: 2, Source: e.source("system.df", nil), Config: plugin.TableConfig{Columns: DiskUsageColumns(), EmptyText: "No disk usage reported.", Compact: true}},
		{Key: "containers", Label: "Containers", Type: plugin.PanelTable, Span: 2, Source: e.source("containers.list", nil), Config: plugin.TableConfig{Columns: ContainerColumns(), EmptyText: "No containers found.", Watch: e.listWatch("container")}},
		{Key: "events", Label: "Events", Type: plugin.PanelTimeline, Span: 2, Source: e.source("events.list", nil), Config: EventsTimelineConfig(&plugin.DataSource{RouteID: e.id("events.timeline.watch"), Method: plugin.MethodWS})},
	}}
	return plugin.ResourceType{
		Kind: OverviewKind, Title: "Overview",
		List:    plugin.DataSource{RouteID: e.id("overview.list")},
		Columns: []plugin.Column{{Key: "name", Label: "Name"}},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Overview"},
			Tabs:   []plugin.Panel{{Key: "dashboard", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Type: plugin.PanelDashboard, Config: dash}},
		},
	}
}

// ContainerColumns are the container list columns, shared by every table that
// lists containers.
func ContainerColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true, Width: "12rem", MinWidth: "8rem", MaxWidth: "16rem", Priority: plugin.ColumnPriorityHigh},
		{Key: "state", Label: "Status", Type: plugin.ColumnBadge, TextKey: "status", Sortable: true, Filterable: true, Severities: StateSeverities(), Width: "14rem", MinWidth: "9rem", MaxWidth: "16rem", Priority: plugin.ColumnPriorityHigh, Truncate: plugin.TruncateEnd},
		{Key: "health", Label: "Health", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: healthSeverities(), Priority: plugin.ColumnPriorityLow},
		{Key: "image", Label: "Image", Sortable: true, Filterable: true, Width: "10rem", MinWidth: "8rem", MaxWidth: "18rem", Truncate: plugin.TruncateMiddle},
		{Key: "ports", Label: "Ports", MinWidth: "9rem", MaxWidth: "16rem"},
		{Key: "compose", Label: "Project", Sortable: true, Filterable: true, MaxWidth: "10rem", Priority: plugin.ColumnPriorityLow},
		{Key: "composeService", Label: "Service", Sortable: true, Filterable: true, MaxWidth: "10rem", Priority: plugin.ColumnPriorityLow},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnRelativeTime, Sortable: true, Filterable: true, Priority: plugin.ColumnPriorityLow},
	}
}

func composeServiceColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Service", Sortable: true, Filterable: true},
		{Key: "image", Label: "Image", Sortable: true, Filterable: true},
		{Key: "containers", Label: "Containers", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "running", Label: "Running", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "ports", Label: "Ports"},
	}
}

func mountColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "type", Label: "Type", Sortable: true, Filterable: true},
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "source", Label: "Source"},
		{Key: "destination", Label: "Destination", Sortable: true, Filterable: true},
		{Key: "mode", Label: "Mode"},
		{Key: "rw", Label: "Writable", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
	}
}

func (e Engine) containerResource() plugin.ResourceType {
	running := WhenState("running")
	return plugin.ResourceType{
		Kind: "container", Title: "Containers",
		List:    plugin.DataSource{RouteID: e.id("containers.list")},
		Watch:   e.listWatch("container"),
		Columns: ContainerColumns(),
		Actions: plugin.ResourceActions{
			Toolbar: []string{e.id("container.create"), e.id("containers.prune")},
			Row:     []string{e.id("container.start"), e.id("container.stop"), e.id("container.restart"), e.id("container.kill"), e.id("container.remove")},
			Detail: []string{
				e.id("container.open"), e.id("container.start"), e.id("container.stop"), e.id("container.restart"),
				e.id("container.pause"), e.id("container.unpause"), e.id("container.kill"), e.id("container.rename"),
				e.id("container.commit"), e.id("container.redeploy"), e.id("container.remove"),
			},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "state", Severities: StateSeverities()},
			Tabs: []plugin.Panel{
				e.overviewTab("container", ContainerOverviewDetailConfig(), uidParams()),
				{Key: "stats", Label: "Stats", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: e.id("container.stats"), Method: plugin.MethodWS, Params: uidParams()}, Config: ContainerStatsConfig(), VisibleWhen: running},
				{Key: "processes", Label: "Processes", Icon: plugin.Lucide("list-tree"), Type: plugin.PanelTable, Source: e.source("container.processes", uidParams()), Config: plugin.TableConfig{Columns: ProcessColumns(), EmptyText: "No processes found."}, VisibleWhen: running},
				{Key: "logs", Label: "Logs", Icon: plugin.Lucide("scroll-text"), Type: plugin.PanelLogStream, Source: &plugin.DataSource{RouteID: e.id("container.logs"), Method: plugin.MethodWS, Params: map[string]string{"id": "${resource.uid}", "tail": "200", "follow": "true", "timestamps": "true"}}, Config: plugin.LogStreamConfig{Since: true, Tail: true}},
				{Key: "terminal", Label: "Exec", Icon: plugin.Lucide("terminal"), Type: plugin.PanelTerminal, Source: &plugin.DataSource{RouteID: e.id("container.exec"), Method: plugin.MethodWS, Params: map[string]string{"id": "${resource.uid}", "cols": "80", "rows": "24"}}, Config: plugin.TerminalConfig{Zoom: true, Search: true}, VisibleWhen: running},
				ContainerFilesTab(e.id("container")),
				{Key: "env", Label: "Env", Icon: plugin.Lucide("list"), Type: plugin.PanelTable, Source: e.source("container.env", uidParams()), Config: plugin.TableConfig{Columns: []plugin.Column{{Key: "key", Label: "Key", Sortable: true, Filterable: true}, {Key: "value", Label: "Value"}}, EmptyText: "No environment variables found."}},
				{Key: "mounts", Label: "Mounts", Icon: plugin.Lucide("hard-drive"), Type: plugin.PanelTable, Source: e.source("container.mounts", uidParams()), Config: plugin.TableConfig{Columns: mountColumns(), EmptyText: "No bind mounts or volumes found."}},
				e.inspectTab("container"),
			},
		},
	}
}

func (e Engine) imageResource() plugin.ResourceType {
	columns := []plugin.Column{
		{Key: "repository", Label: "Repository", Sortable: true, Filterable: true},
		{Key: "tags", Label: "Tags"},
		{Key: "shortId", Label: "ID"},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: UsageSeverities()},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "containers", Label: "Containers", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnRelativeTime, Sortable: true, Filterable: true},
	}
	return plugin.ResourceType{
		Kind: "image", Title: "Images", List: plugin.DataSource{RouteID: e.id("images.list")}, Watch: e.listWatch("image"), Columns: columns,
		Actions: plugin.ResourceActions{
			Toolbar: []string{e.id("image.pull"), e.id("image.build"), e.id("images.prune"), e.id("images.prune.unused")},
			Row:     []string{e.id("image.remove")},
			Detail:  []string{e.id("image.tag"), e.id("image.push"), e.id("image.remove")},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				e.overviewTab("image", ImageOverviewDetailConfig(), uidParams()),
				{Key: "history", Label: "History", Icon: plugin.Lucide("history"), Type: plugin.PanelTable, Source: e.source("image.history", uidParams()), Config: plugin.TableConfig{Columns: ImageHistoryColumns(), EmptyText: "No image history found."}},
				e.inspectTab("image"),
			},
		},
	}
}

func (e Engine) volumeResource() plugin.ResourceType {
	columns := []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: UsageSeverities()},
		{Key: "driver", Label: "Driver", Sortable: true, Filterable: true},
		{Key: "scope", Label: "Scope", Sortable: true, Filterable: true},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "refs", Label: "Containers", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "usedBy", Label: "Used by"},
		{Key: "compose", Label: "Project", Sortable: true, Filterable: true},
	}
	return plugin.ResourceType{
		Kind: "volume", Title: "Volumes", List: plugin.DataSource{RouteID: e.id("volumes.list")}, Watch: e.listWatch("volume"), Columns: columns,
		Actions: plugin.ResourceActions{
			Toolbar: []string{e.id("volume.create"), e.id("volumes.prune")},
			Row:     []string{e.id("volume.remove")},
			Detail:  []string{e.id("volume.backup"), e.id("volume.remove")},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				e.overviewTab("volume", VolumeOverviewDetailConfig(), uidParams()),
				e.inspectTab("volume"),
			},
		},
	}
}

func (e Engine) networkResource() plugin.ResourceType {
	columns := []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "driver", Label: "Driver", Sortable: true, Filterable: true},
		{Key: "scope", Label: "Scope", Sortable: true, Filterable: true},
		{Key: "internal", Label: "Internal", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "attachable", Label: "Attachable", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "ingress", Label: "Ingress", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnDateTime, Sortable: true, Filterable: true},
		{Key: "compose", Label: "Project", Sortable: true, Filterable: true},
	}
	return plugin.ResourceType{
		Kind: "network", Title: "Networks", List: plugin.DataSource{RouteID: e.id("networks.list")}, Watch: e.listWatch("network"), Columns: columns,
		Actions: plugin.ResourceActions{
			Toolbar: []string{e.id("network.create"), e.id("networks.prune")},
			Row:     []string{e.id("network.remove")},
			Detail:  []string{e.id("network.connect"), e.id("network.disconnect"), e.id("network.remove")},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				e.overviewTab("network", NetworkOverviewDetailConfig(), uidParams()),
				{Key: "ports", Label: "Ports", Icon: plugin.Lucide("network"), Type: plugin.PanelTable, Source: e.source("network.ports", uidParams()), Config: plugin.TableConfig{Columns: NetworkPortColumns(), EmptyText: "No published ports found.", RefreshIntervalMs: 5000}},
				{Key: "topology", Label: "Topology", Icon: plugin.Lucide("git-fork"), Type: plugin.PanelGraph, Source: e.source("network.topology", nil), Config: plugin.GraphConfig{Layout: plugin.GraphLayoutGrid, FitView: true}},
				e.inspectTab("network"),
			},
		},
	}
}

func (e Engine) composeResource() plugin.ResourceType {
	columns := []plugin.Column{
		{Key: "name", Label: "Project", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: ComposeSeverities()},
		{Key: "services", Label: "Services", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "containers", Label: "Containers", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "running", Label: "Running", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "workingDir", Label: "Working dir"},
		{Key: "config", Label: "Config"},
	}
	project := map[string]string{"project": "${resource.uid}"}
	return plugin.ResourceType{
		Kind: "compose", Title: "Compose", List: plugin.DataSource{RouteID: e.id("compose.list")}, Watch: e.listWatch("compose"), Columns: columns,
		Actions: plugin.ResourceActions{
			Row:    []string{e.id("compose.up"), e.id("compose.stop"), e.id("compose.restart"), e.id("compose.down")},
			Detail: []string{e.id("compose.up"), e.id("compose.stop"), e.id("compose.restart"), e.id("compose.down")},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: ComposeSeverities()},
			Tabs: append([]plugin.Panel{
				e.overviewTab("compose", ComposeOverviewDetailConfig(), project),
				{Key: "containers", Label: "Containers", Icon: plugin.Lucide("box"), Type: plugin.PanelTable, Source: e.source("compose.containers", project), Config: plugin.TableConfig{Columns: ContainerColumns(), EmptyText: "No containers found in this project.", RefreshIntervalMs: 5000}},
				{Key: "services", Label: "Services", Icon: plugin.Lucide("workflow"), Type: plugin.PanelTable, Source: e.source("compose.services", project), Config: plugin.TableConfig{Columns: composeServiceColumns(), EmptyText: "No Compose services found in this project.", RefreshIntervalMs: 5000}},
				{Key: "logs", Label: "Logs", Icon: plugin.Lucide("scroll-text"), Type: plugin.PanelLogStream, Source: &plugin.DataSource{RouteID: e.id("compose.logs"), Method: plugin.MethodWS, Params: map[string]string{"project": "${resource.uid}", "tail": "200", "follow": "true", "timestamps": "true"}}, Config: plugin.LogStreamConfig{Since: true, Tail: true}},
			}, e.composeFileTab(project)...),
		},
	}
}

// composeFileTab edits the project's Compose file: Review shows the diff after
// `docker compose config` accepts the edit, and Deploy writes it and runs up.
func (e Engine) composeFileTab(project map[string]string) []plugin.Panel {
	if !e.ComposeEditor {
		return nil
	}
	return []plugin.Panel{{
		Key: "file", Label: "Compose file", Icon: plugin.Lucide("file-code"), Type: plugin.PanelCodeEditor,
		Source:      e.source("compose.file", project),
		VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "config", Op: plugin.OpNotEmpty}}},
		Config: plugin.CodeEditorConfig{
			Language:         "yaml",
			SaveRouteID:      e.id("compose.apply"),
			SaveMethod:       plugin.MethodPost,
			SaveParams:       project,
			RefreshField:     "content",
			DryRunKey:        "dryRun",
			OriginalKey:      "original",
			SaveLabel:        "Deploy",
			ReviewBeforeSave: true,
			WarningsField:    "warnings",
			ReviewNote:       "Deploy writes the file and runs docker compose up -d. Variables resolve from the project's .env file only, not from the shell the project was first started from.",
			SaveToast:        &plugin.SaveToast{Summary: "Deployed"},
		},
	}}
}
