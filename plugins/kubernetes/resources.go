package kubernetes

import "github.com/charlesng35/shellcn/sdk/plugin"

// customResourceKind is the single generic ResourceType every CRD list reuses;
// the concrete GVR arrives as a list param, so one type renders all custom kinds.
const customResourceKind = "customresource"

// namespaceScope is the global header selector that scopes every namespaced list
// to one namespace; options are the cluster's namespaces, empty means all.
func namespaceScope() plugin.ScopeFilter {
	return plugin.ScopeFilter{
		Param: "namespace", Label: "Namespace", Icon: plugin.Lucide("layers"), Control: plugin.ScopeAutoComplete,
		OptionsSource: &plugin.DataSource{RouteID: "kubernetes.resource.list", Params: map[string]string{"kind": "namespace"}},
		WatchSource:   &plugin.DataSource{RouteID: "kubernetes.resource.watch", Method: plugin.MethodWS, Params: map[string]string{"kind": "namespace"}, Synced: true},
		ValueField:    "name",
		LabelField:    "name",
		AllLabel:      "All namespaces",
	}
}

func resources() []plugin.ResourceType {
	out := make([]plugin.ResourceType, 0, len(kinds)+3)
	out = append(out, clusterResourceType(), helmReleaseResourceType())
	for _, k := range kinds {
		out = append(out, resourceType(k))
	}
	return append(out, customResourceType())
}

func resourceType(k kind) plugin.ResourceType {
	getParams := map[string]string{"kind": k.name, "name": "${resource.name}"}
	if k.namespaced {
		getParams["namespace"] = "${resource.namespace}"
	}
	toolbarActions := []string{}
	if !k.noCreate {
		toolbarActions = append(toolbarActions, "kubernetes.create."+k.name)
	}
	rowActions := []string{}
	if !k.noDelete {
		rowActions = append(rowActions, "kubernetes.resource.delete")
	}
	detailActions := detailActionIDs(k)

	tabs := []plugin.Panel{
		overviewTab(k, getParams),
		yamlTab(k),
		describeTab(getParams),
	}
	tabs = append(tabs, k.detailTabs...)
	tabs = append(tabs, eventsTab(k))

	return plugin.ResourceType{
		Kind:     k.name,
		Title:    k.title,
		List:     plugin.DataSource{RouteID: "kubernetes.resource.list", Params: map[string]string{"kind": k.name}},
		Watch:    &plugin.DataSource{RouteID: "kubernetes.resource.watch", Method: plugin.MethodWS, Params: map[string]string{"kind": k.name}, Synced: true},
		Columns:  k.columns,
		Controls: k.controls,
		Actions: plugin.ResourceActions{
			Toolbar: toolbarActions,
			Row:     rowActions,
			Detail:  detailActions,
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "status", Severities: columnSeverities(k.columns, "status")},
			Tabs:   tabs,
		},
	}
}

func detailActionIDs(k kind) []string {
	out := make([]string, 0, len(k.actionIDs))
	for _, id := range k.actionIDs {
		if k.noDelete && id == "kubernetes.resource.delete" {
			continue
		}
		out = append(out, id)
	}
	return out
}

// customResourceType renders any CRD instance list/detail. The CRD's GVR travels
// in the list params (and per-row "scope"), so one type covers every custom kind.
func customResourceType() plugin.ResourceType {
	return plugin.ResourceType{
		Kind:  customResourceKind,
		Title: "Custom Resource",
		List:  plugin.DataSource{RouteID: "kubernetes.resource.list"},
		// No static columns: the CRD's own printer columns are fetched at runtime.
		ColumnsSource: &plugin.DataSource{RouteID: "kubernetes.resource.columns"},
		Actions: plugin.ResourceActions{
			Toolbar: []string{"kubernetes.create.customresource"},
			Row:     []string{"kubernetes.customresource.delete"},
			Detail:  []string{"kubernetes.customresource.delete"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				crdOverviewTab(),
				customResourceYAMLTab(),
				describeTab(map[string]string{"kind": "${resource.scope}", "namespace": "${resource.namespace}", "name": "${resource.name}"}),
				customResourceEventsTab(),
			},
		},
	}
}

func overviewTab(k kind, params map[string]string) plugin.Panel {
	cfg := overviewDetailConfig(k)
	cfg.Watch = objectWatchSource(params)
	return plugin.Panel{
		Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail,
		Source: &plugin.DataSource{RouteID: "kubernetes.resource.overview", Params: params},
		Config: cfg,
	}
}

func crdOverviewTab() plugin.Panel {
	params := map[string]string{"kind": "${resource.scope}", "namespace": "${resource.namespace}", "name": "${resource.name}"}
	cfg := genericOverviewDetailConfig()
	cfg.Watch = objectWatchSource(params)
	return plugin.Panel{
		Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail,
		Source: &plugin.DataSource{RouteID: "kubernetes.resource.overview", Params: params},
		Config: cfg,
	}
}

func objectWatchSource(params map[string]string) *plugin.DataSource {
	return &plugin.DataSource{RouteID: "kubernetes.resource.object.watch", Method: plugin.MethodWS, Params: params, Synced: true}
}

func actions() []plugin.Action {
	uid := map[string]string{"kind": "${resource.kind}", "namespace": "${resource.namespace}", "name": "${resource.name}"}
	customUID := map[string]string{"kind": "${resource.scope}", "namespace": "${resource.namespace}", "name": "${resource.name}"}
	// RBAC gates from the detail record's nested can map (see accessReview); absent
	// in list rows, so these fail open there and only disable an action in detail.
	canDelete := plugin.Rule{Field: "can.delete", Op: plugin.OpEq, Value: true}
	canPatch := plugin.Rule{Field: "can.patch", Op: plugin.OpEq, Value: true}
	// Cluster-scoped objects leave namespace empty; the template then falls back to the name.
	nsTarget := "${resource.namespace}/${resource.name}"
	base := []plugin.Action{
		{ID: "kubernetes.resource.delete", Label: "Delete", Icon: plugin.Lucide("trash"), RouteID: "kubernetes.resource.delete", Params: uid, Target: nsTarget, Confirm: true, ConfirmText: "Kubernetes may also delete dependent objects through owner references and finalizers.", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canDelete}}, OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "resource", Other: "resources"}},
		{ID: "kubernetes.customresource.delete", Label: "Delete", Icon: plugin.Lucide("trash"), RouteID: "kubernetes.resource.delete", Params: customUID, Target: nsTarget, Confirm: true, ConfirmText: "Kubernetes may also delete dependent objects through owner references and finalizers.", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canDelete}}, OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "custom resource", Other: "custom resources"}},
		{ID: "kubernetes.resource.scale", Label: "Scale replicas", Icon: plugin.Lucide("move-vertical"), RouteID: "kubernetes.resource.scale", Params: uid, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}},
		{ID: "kubernetes.resource.restart", Label: "Restart rollout", Icon: plugin.Lucide("refresh-cw"), RouteID: "kubernetes.resource.restart", Params: uid, Confirm: true, ConfirmText: "Restart this workload by updating its pod template? This starts a rolling replacement of matching Pods.", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Group: "Rollout"},
		{ID: "kubernetes.node.cordon", Label: "Cordon", Icon: plugin.Lucide("ban"), RouteID: "kubernetes.node.cordon", Params: uid, Confirm: true, ConfirmText: "Mark this node unschedulable?", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "unschedulable", Op: plugin.OpNeq, Value: true}, canPatch}}, Group: "Scheduling"},
		{ID: "kubernetes.node.uncordon", Label: "Uncordon", Icon: plugin.Lucide("circle-check"), RouteID: "kubernetes.node.uncordon", Params: uid, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "unschedulable", Op: plugin.OpEq, Value: true}, canPatch}}, Group: "Scheduling"},
		{ID: "kubernetes.node.drain", Label: "Drain", Icon: plugin.Lucide("trash-2"), RouteID: "kubernetes.node.drain", Params: uid, Confirm: true, ConfirmText: "Cordon this node and evict eligible Pods? DaemonSet and mirror Pods are skipped; PodDisruptionBudgets can block eviction.", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Group: "Scheduling"},
		{ID: "kubernetes.rollout.undo", Label: "Undo rollout", Icon: plugin.Lucide("undo-2"), RouteID: "kubernetes.rollout.undo", Params: uid, Confirm: true, ConfirmText: "Roll back to the previous revision of the pod template? This starts a rolling replacement of matching Pods.", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Group: "Rollout"},
		{ID: "kubernetes.rollout.pause", Label: "Pause rollout", Icon: plugin.Lucide("pause"), RouteID: "kubernetes.rollout.pause", Params: uid, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "paused", Op: plugin.OpNeq, Value: true}}}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Group: "Rollout"},
		{ID: "kubernetes.rollout.resume", Label: "Resume rollout", Icon: plugin.Lucide("play"), RouteID: "kubernetes.rollout.resume", Params: uid, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "paused", Op: plugin.OpEq, Value: true}}}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Group: "Rollout"},
		rollbackAction(),
		helmRollbackAction(),
		helmRevealValuesAction(),
		{ID: "kubernetes.cronjob.suspend", Label: "Suspend", Icon: plugin.Lucide("pause"), RouteID: "kubernetes.cronjob.suspend", Params: uid, Confirm: true, ConfirmText: "Stop scheduling new Jobs from this CronJob? Running Jobs keep running.", VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "suspend", Op: plugin.OpNeq, Value: true}}}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Bulk: true, Noun: &plugin.Noun{One: "CronJob", Other: "CronJobs"}},
		{ID: "kubernetes.cronjob.resume", Label: "Resume", Icon: plugin.Lucide("play"), RouteID: "kubernetes.cronjob.resume", Params: uid, VisibleWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "suspend", Op: plugin.OpEq, Value: true}}}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}, Bulk: true, Noun: &plugin.Noun{One: "CronJob", Other: "CronJobs"}},
		{ID: "kubernetes.cronjob.trigger", Label: "Trigger now", Icon: plugin.Lucide("play"), RouteID: "kubernetes.cronjob.trigger", Params: uid, Confirm: true, ConfirmText: "Create a one-off Job from this CronJob now? This does not change the schedule.", SuccessText: "Job started from ${resource.name}", EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{canPatch}}},
		{ID: "kubernetes.service.open", Label: "Open", Icon: plugin.Lucide("external-link"), RouteID: "kubernetes.service.open", Open: plugin.OpenURL, Params: map[string]string{"namespace": "${resource.namespace}", "name": "${resource.name}"}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "ports", Op: plugin.OpNotEmpty}, {Field: "type", Op: plugin.OpNeq, Value: "ExternalName"}}}},
		{ID: "kubernetes.pod.open", Label: "Open", Icon: plugin.Lucide("external-link"), RouteID: "kubernetes.pod.open", Open: plugin.OpenURL, Params: map[string]string{"namespace": "${resource.namespace}", "name": "${resource.name}"}, EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "ports", Op: plugin.OpNotEmpty}, {Field: "status", Op: plugin.OpEq, Value: "Running"}}}},
		debugAction(),
	}
	base = append(base, clusterShellAction(), applyYAMLAction())
	base = append(base, configDataActions()...)
	for _, k := range kinds {
		base = append(base, createAction(k))
	}
	return append(base, createCustomResourceAction())
}
