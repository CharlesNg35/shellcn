package kubernetes

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	klabels "k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const clusterKind = "cluster"

var podsGVR = schema.GroupVersionResource{Version: "v1", Resource: "pods"}

func mapPods(items []unstructured.Unstructured) []Row {
	rows := make([]Row, 0, len(items))
	for i := range items {
		o := items[i].Object
		row := commonRow(o)
		for k, v := range podRow(o) {
			row[k] = v
		}
		row[plugin.RowRef] = plugin.ResourceIdentity{Kind: "pod", Namespace: refNS(o), Name: refName(o), UID: str(o, "metadata", "uid")}
		rows = append(rows, row)
	}
	return rows
}

// ClusterList returns the single cluster row backing the Overview dashboard.
func ClusterList(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	row := Row{"name": "Cluster", "uid": clusterKind, plugin.RowRef: plugin.ResourceIdentity{Kind: clusterKind, Name: "Cluster", UID: clusterKind}}
	if v, err := s.clientset.Discovery().ServerVersion(); err == nil {
		row["version"] = v.GitVersion
	}
	if nodes, err := s.clientset.CoreV1().Nodes().List(rc.Ctx, metav1.ListOptions{}); err == nil {
		row["nodes"] = len(nodes.Items)
	}
	return plugin.Page[Row]{Items: []Row{row}, Total: ptr(1)}, nil
}

// NodePods lists the pods scheduled on a node (for the node detail).
func NodePods(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	list, err := s.Dynamic().Resource(podsGVR).List(rc.Ctx, metav1.ListOptions{
		FieldSelector: nodePodSelector(rc.Param("name")),
	})
	if err != nil {
		return nil, apiErr(err)
	}
	return pageRows(rc, mapPods(list.Items))
}

// WorkloadPods lists the pods a workload owns, matched by its selector labels.
func WorkloadPods(rc *plugin.RequestContext) (any, error) {
	s, k, name, err := resourceTarget(rc)
	if err != nil {
		return nil, err
	}
	o, err := s.get(rc, k, name)
	if err != nil {
		return nil, apiErr(err)
	}
	sel := workloadSelector(k, o.Object)
	if sel == "" {
		return pageRows(rc, nil)
	}
	list, err := s.Dynamic().Resource(podsGVR).Namespace(o.GetNamespace()).List(rc.Ctx, metav1.ListOptions{LabelSelector: sel})
	if err != nil {
		return nil, apiErr(err)
	}
	return pageRows(rc, mapPods(list.Items))
}

func labelSelector(values map[string]any) string {
	set := klabels.Set{}
	for k, v := range values {
		if sv, ok := v.(string); ok {
			set[k] = sv
		}
	}
	return set.AsSelector().String()
}

func workloadSelector(k kind, object map[string]any) string {
	if k.name == "replicationcontroller" {
		return labelSelector(mapField(object, "spec", "selector"))
	}
	return labelSelector(mapField(object, "spec", "selector", "matchLabels"))
}

// clusterResourceType is the Overview dashboard: live cluster metrics, the node
// list, and recent events — composed from generic panels.
func clusterResourceType() plugin.ResourceType {
	dash := plugin.DashboardConfig{Cells: []plugin.Panel{
		{
			Key: "metrics", Label: "Cluster metrics", Type: plugin.PanelMetrics, Span: 2,
			Source: &plugin.DataSource{RouteID: "kubernetes.cluster.metrics", Method: plugin.MethodWS}, Config: clusterMetricsConfig(),
		},
		{
			Key: "nodes", Label: "Nodes", Type: plugin.PanelTable, Span: 2,
			Source: &plugin.DataSource{RouteID: "kubernetes.resource.list", Params: map[string]string{"kind": "node"}},
			Config: kindColumnsConfig("node"),
		},
		{
			Key: "events", Label: "Recent events", Type: plugin.PanelTimeline, Span: 2,
			Source: &plugin.DataSource{RouteID: "kubernetes.resource.list", Params: map[string]string{"kind": "event"}},
			Config: eventTimelineConfig(nil),
		},
	}}
	return plugin.ResourceType{
		Kind:    clusterKind,
		Title:   "Overview",
		List:    plugin.DataSource{RouteID: "kubernetes.cluster.list"},
		Columns: []plugin.Column{nameCol(), col("version", "Version"), col("nodes", "Nodes", num)},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "Cluster Overview"},
			Tabs: []plugin.Panel{
				{Key: "dashboard", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Type: plugin.PanelDashboard, Config: dash},
			},
		},
	}
}

// kindColumnsConfig reuses a catalog kind's declared columns for an embedded
// dashboard table, so it matches the full list view (badges and all).
func kindColumnsConfig(name string) plugin.TableConfig {
	if k, ok := kindByName(name); ok {
		return plugin.TableConfig{Columns: k.columns}
	}
	return plugin.TableConfig{}
}

func podsTableConfig() plugin.TableConfig {
	return plugin.TableConfig{Columns: []plugin.Column{
		col("name", "Name"), col("ready", "Ready", notSort), col("status", "Status", statusBadge(podSeverities)),
		col("restarts", "Restarts", num), col("node", "Node"), ageCol(),
	}}
}

// nodeDetailTabs adds live Metrics + scheduled Pods to a node's detail.
func nodeDetailTabs() []plugin.Panel {
	return []plugin.Panel{
		nodeConditionsTab(),
		{
			Key: "metrics", Label: "Metrics", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics,
			Source: &plugin.DataSource{RouteID: "kubernetes.node.metrics", Method: plugin.MethodWS, Params: map[string]string{"name": "${resource.name}"}},
			Config: nodeMetricsConfig(),
		},
		{
			Key: "pods", Label: "Pods", Icon: plugin.Lucide("box"), Type: plugin.PanelTable,
			Source: &plugin.DataSource{RouteID: "kubernetes.node.pods", Params: map[string]string{"name": "${resource.name}"}},
			Config: podsTableConfig(),
		},
	}
}

// workloadPodsTab adds the owned-Pods table to a workload's detail.
func workloadPodsTab(kindName string) plugin.Panel {
	return plugin.Panel{
		Key: "pods", Label: "Pods", Icon: plugin.Lucide("box"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "kubernetes.workload.pods", Params: map[string]string{"kind": kindName, "namespace": "${resource.namespace}", "name": "${resource.name}"}},
		Config: podsTableConfig(),
	}
}

func workloadLogsTab(kindName string) plugin.Panel {
	return plugin.Panel{
		Key: "logs", Label: "Logs", Icon: plugin.Lucide("scroll-text"), Type: plugin.PanelLogStream,
		Source: &plugin.DataSource{
			RouteID: "kubernetes.workload.logs", Method: plugin.MethodWS,
			Params: map[string]string{"kind": kindName, "namespace": "${resource.namespace}", "name": "${resource.name}", "follow": "true", "tail": "500", "timestamps": "true"},
		},
		Config: plugin.LogStreamConfig{Since: true, Tail: true},
	}
}

func workloadDetailTabs(kindName string) []plugin.Panel {
	tabs := []plugin.Panel{workloadPodsTab(kindName), workloadLogsTab(kindName)}
	if historyKinds[kindName] {
		tabs = append(tabs, rolloutHistoryTab(kindName))
	}
	return tabs
}

// rolloutHistoryTab lists the workload's revisions, each with a roll back action.
func rolloutHistoryTab(kindName string) plugin.Panel {
	return plugin.Panel{
		Key: "history", Label: "History", Icon: plugin.Lucide("history"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "kubernetes.rollout.history", Params: map[string]string{"kind": kindName, "namespace": "${resource.namespace}", "name": "${resource.name}"}},
		Config: plugin.TableConfig{
			Columns: []plugin.Column{
				col("revision", "Revision", num),
				col("state", "State", statusBadge(map[string]plugin.Severity{"current": plugin.SeveritySuccess, "previous": plugin.SeverityInfo})),
				col("images", "Images", notSort),
				col("changeCause", "Change cause", notSort),
				col("createdAt", "Created", func(c *plugin.Column) { c.Type = plugin.ColumnRelativeTime }),
			},
			RowActionIDs: []string{"kubernetes.rollout.rollback"},
			EmptyText:    "No revisions recorded yet.",
		},
	}
}

func rollbackAction() plugin.Action {
	return plugin.Action{
		ID: "kubernetes.rollout.rollback", Label: "Roll back to this revision", Icon: plugin.Lucide("undo-2"),
		RouteID: "kubernetes.rollout.rollback",
		Params: map[string]string{
			"kind": "${record.workloadKind}", "namespace": "${record.namespace}",
			"name": "${record.workload}", "revision": "${record.revision}",
		},
		Target:      "${record.workload} to revision ${record.revision}",
		SuccessText: "${record.workload} rolled back to revision ${record.revision}",
		Confirm:     true,
		ConfirmText: "Restore the pod template of this revision? This starts a rolling replacement of matching Pods.",
		EnabledWhen: &plugin.Condition{AllOf: []plugin.Rule{{Field: "current", Op: plugin.OpNeq, Value: true}}},
	}
}

// cronJobJobsTab lists the Jobs a CronJob created, newest first.
func cronJobJobsTab() plugin.Panel {
	return plugin.Panel{
		Key: "jobs", Label: "Jobs", Icon: plugin.Lucide("square-check"), Type: plugin.PanelTable,
		Source: &plugin.DataSource{RouteID: "kubernetes.cronjob.jobs", Params: map[string]string{"kind": "cronjob", "namespace": "${resource.namespace}", "name": "${resource.name}"}},
		Config: plugin.TableConfig{Columns: jobColumns(), EmptyText: "This CronJob has not created any Jobs yet."},
	}
}

func clusterMetricsConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Usage: []plugin.MetricUsage{
			{Key: "cpuPct", Label: "CPU usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "cpuPct", UsedKey: "cpu", TotalKey: "cpuCapacity", UsedType: plugin.ColumnNumber, TotalType: plugin.ColumnNumber, TotalLabel: "of", Unit: "core(s)", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}},
			{Key: "memPct", Label: "Memory usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "memPct", UsedKey: "mem", TotalKey: "memCapacity", UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)}},
		},
		Stats: []plugin.MetricStat{
			{Key: "pods", Label: "Pods"},
			{Key: "nodes", Label: "Nodes"},
		},
		Series: []plugin.MetricSeries{
			{Key: "cpu", Label: "CPU cores"},
			{Key: "mem", Label: "Memory", Unit: "bytes"},
		},
	}
}

func nodeMetricsConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Usage: []plugin.MetricUsage{
			{Key: "cpuPct", Label: "CPU usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "cpuPct", UsedKey: "cpu", TotalKey: "cpuCapacity", UsedType: plugin.ColumnNumber, TotalType: plugin.ColumnNumber, TotalLabel: "of", Unit: "core(s)", WarnAt: plugin.Threshold(75), CriticalAt: plugin.Threshold(90)}},
			{Key: "memPct", Label: "Memory usage", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "memPct", UsedKey: "mem", TotalKey: "memCapacity", UsedType: plugin.ColumnBytes, TotalType: plugin.ColumnBytes, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(95)}},
		},
		Series: []plugin.MetricSeries{
			{Key: "cpu", Label: "CPU cores"},
			{Key: "mem", Label: "Memory", Unit: "bytes"},
		},
	}
}
