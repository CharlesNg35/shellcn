package kubernetes

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/watch"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// resourceActionIDs collects every action a resource list/row/detail references.
func resourceActionIDs() map[string]bool {
	ids := map[string]bool{}
	add := func(list []string) {
		for _, id := range list {
			ids[id] = true
		}
	}
	for _, r := range resources() {
		add(r.Actions.Detail)
		add(r.Actions.Row)
		add(r.Actions.Toolbar)
	}
	return ids
}

// Dock is reserved for header affordances; a resource-bound action must surface
// as a detail tab or a dialog, never a dock.
func TestResourceActionsNeverOpenDock(t *testing.T) {
	referenced := resourceActionIDs()
	for _, a := range actions() {
		if referenced[a.ID] && a.Open == plugin.OpenDock {
			t.Errorf("resource action %q opens a dock; use a detail tab or a dialog", a.ID)
		}
	}
}

func TestHeaderActionsResolveToActions(t *testing.T) {
	byID := map[string]plugin.Action{}
	for _, a := range actions() {
		byID[a.ID] = a
	}
	for _, id := range headerActionIDs() {
		if _, ok := byID[id]; !ok {
			t.Errorf("header action %q has no matching action", id)
		}
	}
	if a := byID["kubernetes.cluster.shell"]; a.Open != plugin.OpenDock || a.Panel != plugin.PanelTerminal {
		t.Errorf("cluster shell should dock a terminal, got open=%q panel=%q", a.Open, a.Panel)
	}
	if a := byID["kubernetes.cluster.apply"]; a.Open != plugin.OpenDialog || a.Panel != plugin.PanelCodeEditor {
		t.Errorf("apply YAML should open a code-editor dialog, got open=%q panel=%q", a.Open, a.Panel)
	}
}

func TestClusterShellUsesDedicatedPermission(t *testing.T) {
	for _, r := range Routes() {
		if r.ID == "kubernetes.cluster.shell" {
			if r.Permission != permClusterShell {
				t.Fatalf("cluster shell permission = %q, want %q", r.Permission, permClusterShell)
			}
			if r.Permission == "kubernetes.pods.exec" {
				t.Fatal("cluster shell must not share the pod exec permission")
			}
			return
		}
	}
	t.Fatal("cluster shell route missing")
}

func TestEventsUseTimelinePanels(t *testing.T) {
	cluster := clusterResourceType()
	dashboard := cluster.Detail.Tabs[0]
	cfg, ok := dashboard.Config.(plugin.DashboardConfig)
	if !ok {
		t.Fatalf("cluster dashboard config = %T, want DashboardConfig", dashboard.Config)
	}
	found := false
	for _, cell := range cfg.Cells {
		if cell.Key != "events" {
			continue
		}
		found = true
		if cell.Type != plugin.PanelTimeline {
			t.Fatalf("cluster events panel = %q, want timeline", cell.Type)
		}
		if timeline, ok := cell.Config.(plugin.TimelineConfig); !ok || timeline.RefreshIntervalMs == 0 {
			t.Fatalf("cluster events timeline config = %#v, want refreshable TimelineConfig", cell.Config)
		}
	}
	if !found {
		t.Fatal("cluster dashboard events panel missing")
	}

	var pod kind
	for _, k := range kinds {
		if k.name == "pod" {
			pod = k
			break
		}
	}
	if pod.name == "" {
		t.Fatal("pod kind missing")
	}
	podEvents := eventsTab(pod)
	if podEvents.Type != plugin.PanelTimeline {
		t.Fatalf("pod events panel = %q, want timeline", podEvents.Type)
	}
	timeline, ok := podEvents.Config.(plugin.TimelineConfig)
	if !ok || timeline.TimestampField != "createdAt" || timeline.SeverityField != "type" {
		t.Fatalf("pod events timeline config = %#v", podEvents.Config)
	}
}

func TestResourceOverviewsUseStructuredPanels(t *testing.T) {
	for _, k := range kinds {
		res := resourceType(k)
		if len(res.Detail.Tabs) == 0 {
			t.Fatalf("%s detail tabs missing", k.name)
		}
		overview := res.Detail.Tabs[0]
		if overview.Key != "overview" || overview.Type != plugin.PanelObjectDetail {
			t.Fatalf("%s overview = key %q panel %q, want structured object detail", k.name, overview.Key, overview.Type)
		}
		if overview.Source == nil || overview.Source.RouteID != "kubernetes.resource.overview" {
			t.Fatalf("%s overview source = %+v", k.name, overview.Source)
		}
		cfg, ok := overview.Config.(plugin.ObjectDetailConfig)
		if !ok || len(cfg.Sections) == 0 || !cfg.RawToggle {
			t.Fatalf("%s overview config = %#v, want structured sections with raw toggle", k.name, overview.Config)
		}
	}
}

func TestPodDetailHasMetricsLogsAndShell(t *testing.T) {
	var pod kind
	for _, k := range kinds {
		if k.name == "pod" {
			pod = k
		}
	}
	if pod.name == "" {
		t.Fatal("pod kind missing")
	}
	res := resourceType(pod)
	var order []string
	for _, tab := range res.Detail.Tabs {
		order = append(order, tab.Key)
	}
	want := []string{"overview", "yaml", "describe", "containers", "metrics", "logs", "terminal", "files", "events"}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("pod detail tabs = %v, want %v", order, want)
	}
	metrics := res.Detail.Tabs[4]
	if metrics.Type != plugin.PanelMetrics || metrics.Source == nil || metrics.Source.RouteID != "kubernetes.pod.metrics" {
		t.Fatalf("pod metrics tab = %+v", metrics)
	}
	cfg, ok := metrics.Config.(plugin.MetricsConfig)
	if !ok || len(cfg.Stats) == 0 || len(cfg.Usage) != 0 || len(cfg.Series) == 0 || len(cfg.Gauges) != 0 {
		t.Fatalf("pod metrics config = %#v", metrics.Config)
	}
	if !conditionRequiresStatus(metrics.VisibleWhen, "Running") {
		t.Fatalf("pod metrics should only show for running pods, got %#v", metrics.VisibleWhen)
	}
	terminal := res.Detail.Tabs[6]
	if !conditionRequiresStatus(terminal.VisibleWhen, "Running") {
		t.Fatalf("pod shell should only show for running pods, got %#v", terminal.VisibleWhen)
	}
	termCfg, ok := terminal.Config.(plugin.TerminalConfig)
	if !ok || len(termCfg.Controls) != 1 || termCfg.Controls[0].Param != "container" ||
		termCfg.Controls[0].OptionsSource == nil ||
		termCfg.Controls[0].OptionsSource.RouteID != "kubernetes.pod.containers" {
		t.Fatalf("pod shell should offer a container picker, got %#v", terminal.Config)
	}
	logs := res.Detail.Tabs[5]
	if logs.VisibleWhen != nil {
		t.Fatalf("pod logs should stay available for terminated/crashing pods, got %#v", logs.VisibleWhen)
	}
}

func TestWorkloadDetailsExposePodsAndLogs(t *testing.T) {
	for _, name := range []string{"deployment", "statefulset", "daemonset", "replicaset", "job", "replicationcontroller"} {
		k, ok := kindByName(name)
		if !ok {
			t.Fatalf("kind %q missing", name)
		}
		res := resourceType(k)
		var keys []string
		for _, tab := range res.Detail.Tabs {
			keys = append(keys, tab.Key)
		}
		if !hasTab(res.Detail.Tabs, "pods", plugin.PanelTable, "kubernetes.workload.pods") {
			t.Fatalf("%s tabs = %v, missing workload pod table", name, keys)
		}
		if !hasTab(res.Detail.Tabs, "logs", plugin.PanelLogStream, "kubernetes.workload.logs") {
			t.Fatalf("%s tabs = %v, missing workload logs stream", name, keys)
		}
	}
}

func TestCronJobsDoNotExposeDirectWorkloadLogs(t *testing.T) {
	k, ok := kindByName("cronjob")
	if !ok {
		t.Fatal("cronjob kind missing")
	}
	if hasTab(resourceType(k).Detail.Tabs, "logs", plugin.PanelLogStream, "kubernetes.workload.logs") {
		t.Fatal("cronjob should not expose direct workload logs; users inspect the Jobs/Pods created by a run")
	}
}

func TestPodOpenRequiresRunningPodWithPorts(t *testing.T) {
	for _, a := range actions() {
		if a.ID != "kubernetes.pod.open" {
			continue
		}
		if a.EnabledWhen == nil || len(a.EnabledWhen.AllOf) != 2 {
			t.Fatalf("pod open should require ports and running status, got %#v", a.EnabledWhen)
		}
		if !conditionHasRule(a.EnabledWhen, "ports", plugin.OpNotEmpty, nil) {
			t.Fatalf("pod open should require exposed ports, got %#v", a.EnabledWhen)
		}
		if !conditionRequiresStatus(a.EnabledWhen, "Running") {
			t.Fatalf("pod open should require a running pod, got %#v", a.EnabledWhen)
		}
		return
	}
	t.Fatal("pod open action missing")
}

func TestServiceOpenRequiresForwardablePorts(t *testing.T) {
	a := actionByID("kubernetes.service.open")
	if a.ID == "" {
		t.Fatal("service open action missing")
	}
	if !conditionHasRule(a.EnabledWhen, "ports", plugin.OpNotEmpty, nil) {
		t.Fatalf("service open should require ports, got %#v", a.EnabledWhen)
	}
	if !conditionHasRule(a.EnabledWhen, "type", plugin.OpNeq, "ExternalName") {
		t.Fatalf("service open should be disabled for ExternalName services, got %#v", a.EnabledWhen)
	}
}

func TestControllerOwnedKindsDoNotExposeCreateOrDelete(t *testing.T) {
	for _, name := range []string{"event", "endpoints", "endpointslice", "lease", "node"} {
		k, ok := kindByName(name)
		if !ok {
			t.Fatalf("kind %q missing", name)
		}
		res := resourceType(k)
		if hasAction(res.Actions.Toolbar, "kubernetes.create."+name) {
			t.Errorf("%s should not expose Create", name)
		}
		if hasAction(res.Actions.Row, "kubernetes.resource.delete") || hasAction(res.Actions.Detail, "kubernetes.resource.delete") {
			t.Errorf("%s should not expose generic Delete, got row=%v detail=%v", name, res.Actions.Row, res.Actions.Detail)
		}
	}
}

func TestWorkloadStatusIsVisibleInListsAndHeaders(t *testing.T) {
	for _, name := range []string{"deployment", "statefulset", "daemonset", "replicaset", "job"} {
		k, ok := kindByName(name)
		if !ok {
			t.Fatalf("kind %q missing", name)
		}
		res := resourceType(k)
		if !hasColumn(res.Columns, "status") {
			t.Errorf("%s should expose a status badge column", name)
		}
		if res.Detail.Header.StatusField != "status" {
			t.Errorf("%s detail header status = %q, want status", name, res.Detail.Header.StatusField)
		}
	}
}

func TestScaleSchemaDoesNotDefaultToOneReplica(t *testing.T) {
	s := scaleSchema()
	field := s.Groups[0].Fields[0]
	if field.Key != "replicas" || !field.Required {
		t.Fatalf("scale replicas field = %+v", field)
	}
	if field.Default != nil {
		t.Fatalf("scale replicas should not default to a destructive value, got %v", field.Default)
	}
	if len(field.Validators) == 0 || field.Validators[0].Type != plugin.ValidatorMin || field.Validators[0].Value != 0 {
		t.Fatalf("scale replicas should validate a non-negative count, got %+v", field.Validators)
	}
}

func actionByID(id string) plugin.Action {
	for _, a := range actions() {
		if a.ID == id {
			return a
		}
	}
	return plugin.Action{}
}

func hasAction(actions []string, id string) bool {
	for _, got := range actions {
		if got == id {
			return true
		}
	}
	return false
}

func hasColumn(columns []plugin.Column, key string) bool {
	for _, got := range columns {
		if got.Key == key {
			return true
		}
	}
	return false
}

func hasTab(tabs []plugin.Panel, key string, typ plugin.PanelType, routeID string) bool {
	for _, tab := range tabs {
		if tab.Key == key && tab.Type == typ && tab.Source != nil && tab.Source.RouteID == routeID {
			return true
		}
	}
	return false
}

func conditionRequiresStatus(c *plugin.Condition, status string) bool {
	return conditionHasRule(c, "status", plugin.OpEq, status)
}

func conditionHasRule(c *plugin.Condition, field string, op plugin.Operator, value any) bool {
	if c == nil {
		return false
	}
	for _, r := range append(c.AllOf, c.AnyOf...) {
		if r.Field == field && r.Op == op {
			if value == nil {
				return true
			}
			return r.Value == value
		}
	}
	return false
}

func TestCustomResourceDetailHasYAMLAndEvents(t *testing.T) {
	res := customResourceType()
	if strings.Join(res.Actions.Row, ",") != "kubernetes.customresource.delete" || strings.Join(res.Actions.Detail, ",") != "kubernetes.customresource.delete" {
		t.Fatalf("custom resource should use scope-aware delete actions, got row=%v detail=%v", res.Actions.Row, res.Actions.Detail)
	}
	var keys []string
	for _, tab := range res.Detail.Tabs {
		keys = append(keys, tab.Key)
		switch tab.Key {
		case "yaml":
			if tab.Type != plugin.PanelCodeEditor || tab.Source == nil || tab.Source.Params["kind"] != "${resource.scope}" {
				t.Fatalf("custom resource YAML tab should edit the concrete CRD kind, got %+v", tab)
			}
		case "events":
			if tab.Type != plugin.PanelTimeline || tab.Source == nil || tab.Source.Params["kind"] != "${resource.scope}" {
				t.Fatalf("custom resource events tab should use the concrete CRD kind, got %+v", tab)
			}
			if _, ok := tab.Config.(plugin.TimelineConfig); !ok {
				t.Fatalf("custom resource events config = %T, want TimelineConfig", tab.Config)
			}
		}
	}
	want := []string{"overview", "yaml", "describe", "events"}
	if strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Fatalf("custom resource detail tabs = %v, want %v", keys, want)
	}
}

func TestCustomResourceDeleteUsesConcreteScopeKind(t *testing.T) {
	for _, a := range actions() {
		if a.ID != "kubernetes.customresource.delete" {
			continue
		}
		if a.RouteID != "kubernetes.resource.delete" {
			t.Fatalf("custom resource delete route = %q", a.RouteID)
		}
		if a.Params["kind"] != "${resource.scope}" {
			t.Fatalf("custom resource delete kind param = %q, want concrete scope", a.Params["kind"])
		}
		if !a.Confirm || a.OnSuccess == nil || a.OnSuccess.Navigate != plugin.NavigateList {
			t.Fatalf("custom resource delete should confirm and navigate to list, got %+v", a)
		}
		return
	}
	t.Fatal("custom resource delete action missing")
}

func TestAuditShellRBACUsesStreamAuditHook(t *testing.T) {
	var gotResult plugin.AuditResult
	var gotParams map[string]string
	var gotErr error
	rc := plugin.NewRequestContext(context.Background(), plugin.User{ID: "u1"}, nil, nil, nil, nil).
		WithAuditHook(func(_ context.Context, result plugin.AuditResult, params map[string]string, err error) {
			gotResult = result
			gotParams = params
			gotErr = err
		})
	err := errors.New("rbac denied")

	auditShellRBAC(rc, err)

	if gotResult != plugin.AuditError || !errors.Is(gotErr, err) {
		t.Fatalf("audit result = %q err=%v, want error %v", gotResult, gotErr, err)
	}
	if gotParams["operation"] != "cluster-shell-rbac" || gotParams["clusterRole"] != "cluster-admin" {
		t.Fatalf("audit params = %+v", gotParams)
	}
}

func TestInteractiveShellCommand(t *testing.T) {
	got := interactiveShellCommand(rc(nil, nil), true)
	if len(got) != 3 || got[0] != "/bin/sh" || got[1] != "-c" || !strings.Contains(got[2], "exec bash") {
		t.Errorf("a TTY session should prefer bash, got %v", got)
	}
	if got := interactiveShellCommand(rc(nil, nil), false); len(got) != 1 || got[0] != "/bin/sh" {
		t.Errorf("a non-TTY session should get a plain shell, got %v", got)
	}
	if got := interactiveShellCommand(rc(nil, map[string]string{"command": "/bin/zsh"}), true); len(got) != 1 || got[0] != "/bin/zsh" {
		t.Errorf("an explicit command should override, got %v", got)
	}
	candidates := interactiveShellCommands(rc(nil, nil), true)
	if len(candidates) < 2 || candidates[0][0] != "/bin/sh" || candidates[1][0] != "/bin/bash" {
		t.Errorf("a default TTY shell should include fallback candidates, got %v", candidates)
	}
	if got := interactiveShellCommands(rc(nil, map[string]string{"command": "/bin/zsh"}), true); len(got) != 1 || got[0][0] != "/bin/zsh" {
		t.Errorf("an explicit command should not fallback, got %v", got)
	}
}

func TestShellPodIsFixedAndReusable(t *testing.T) {
	p := shellPod(true)
	if p.Name != shellPodName {
		t.Errorf("shell pod needs a fixed name for reuse, got %q", p.Name)
	}
	if p.Labels[shellPodLabel] != "true" {
		t.Error("shell pod should be labelled as a managed cluster shell")
	}
	if p.Spec.ServiceAccountName != shellSAName {
		t.Errorf("shell pod should run as the dedicated SA, got %q", p.Spec.ServiceAccountName)
	}
	if shellPod(false).Spec.ServiceAccountName != "" {
		t.Error("without a usable SA the shell pod should fall back to the namespace default")
	}
}

func TestShellRBACGrantsClusterAdmin(t *testing.T) {
	crb := shellClusterRoleBinding()
	if crb.RoleRef.Name != "cluster-admin" {
		t.Errorf("shell binding should grant cluster-admin, got %q", crb.RoleRef.Name)
	}
	if len(crb.Subjects) != 1 || crb.Subjects[0].Name != shellSAName || crb.Subjects[0].Namespace != shellNamespace {
		t.Errorf("shell binding should target the shell SA, got %+v", crb.Subjects)
	}
}

func TestDeleteActionNavigatesToList(t *testing.T) {
	var del plugin.Action
	for _, a := range actions() {
		if a.ID == "kubernetes.resource.delete" {
			del = a
		}
	}
	if del.ID == "" {
		t.Fatal("delete action missing")
	}
	if del.OnSuccess == nil || del.OnSuccess.Navigate != plugin.NavigateList {
		t.Errorf("delete should navigate back to the list, got %+v", del.OnSuccess)
	}
}

func TestNamespaceIsAGlobalScope(t *testing.T) {
	scope := namespaceScope()
	if scope.Param != "namespace" {
		t.Errorf("namespace scope should set the namespace param, got %q", scope.Param)
	}
	if scope.Control != plugin.ScopeAutoComplete || scope.Multiple {
		t.Errorf("namespace scope should explicitly render as single autocomplete, got control=%q multiple=%v", scope.Control, scope.Multiple)
	}
	if scope.OptionsSource == nil || scope.OptionsSource.Params["kind"] != "namespace" {
		t.Errorf("namespace scope should source options from the namespace list, got %+v", scope.OptionsSource)
	}
	if scope.WatchSource == nil || scope.WatchSource.Params["kind"] != "namespace" || scope.WatchSource.Method != plugin.MethodWS {
		t.Errorf("namespace scope should refresh options from the namespace watch, got %+v", scope.WatchSource)
	}
	if scope.ValueField != "name" || scope.LabelField != "name" {
		t.Errorf("namespace scope should use namespace names as option values/labels, got value=%q label=%q", scope.ValueField, scope.LabelField)
	}
	if scope.AllLabel != "All namespaces" {
		t.Errorf("namespace scope should expose an all-namespaces option, got %q", scope.AllLabel)
	}
}

func TestWatchFrameMapsEventTypeToRendererContract(t *testing.T) {
	obj := &unstructured.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "p1", "namespace": "ns", "uid": "u1"},
	}}
	for eventType, want := range map[watch.EventType]string{
		watch.Added:    "added",
		watch.Modified: "updated",
		watch.Deleted:  "deleted",
	} {
		frame := watchFrame(kind{name: "pod", namespaced: true}, watch.Event{Type: eventType, Object: obj})
		if frame == nil || frame.Type != want {
			t.Fatalf("watch frame type: want %q, got %+v", want, frame)
		}
	}
}

func projectedActions() map[string]plugin.ProjectedAction {
	routes := map[string]plugin.Route{}
	for _, r := range Routes() {
		routes[r.ID] = r
	}
	out := map[string]plugin.ProjectedAction{}
	for _, a := range plugin.BuildProjection(New().Manifest(), routes).Actions {
		out[a.ID] = a
	}
	return out
}

func TestDestructiveActionsNeedTypedConfirmation(t *testing.T) {
	actions := projectedActions()
	for _, id := range []string{"kubernetes.resource.delete", "kubernetes.customresource.delete", "kubernetes.node.drain"} {
		if !plugin.NeedsTypedConfirm(actions[id], nil) {
			t.Errorf("%s must ask the user to type the target", id)
		}
	}
	for _, id := range []string{"kubernetes.node.cordon", "kubernetes.rollout.pause", "kubernetes.cronjob.suspend"} {
		if plugin.NeedsTypedConfirm(actions[id], nil) {
			t.Errorf("%s is reversible and should not need typing", id)
		}
	}
}

func TestRolloutActionsAreWiredToHistoryKinds(t *testing.T) {
	actions := projectedActions()
	for _, name := range []string{"deployment", "statefulset", "daemonset"} {
		k, _ := kindByName(name)
		if !slices.Contains(k.actionIDs, "kubernetes.rollout.undo") {
			t.Errorf("%s lacks rollout undo", name)
		}
		var history *plugin.Panel
		for i := range k.detailTabs {
			if k.detailTabs[i].Key == "history" {
				history = &k.detailTabs[i]
			}
		}
		if history == nil || history.Source.RouteID != "kubernetes.rollout.history" {
			t.Fatalf("%s has no History tab", name)
		}
		cfg, ok := history.Config.(plugin.TableConfig)
		if !ok || !slices.Contains(cfg.RowActionIDs, "kubernetes.rollout.rollback") {
			t.Errorf("%s history rows cannot roll back", name)
		}
	}
	rb := actions["kubernetes.rollout.rollback"]
	if rb.Params["revision"] != "${record.revision}" || rb.Params["name"] != "${record.workload}" || !rb.RequiresConfirm {
		t.Errorf("rollback action = %+v", rb)
	}
	dep, _ := kindByName("deployment")
	if !slices.Contains(dep.actionIDs, "kubernetes.rollout.pause") || !slices.Contains(dep.actionIDs, "kubernetes.rollout.resume") {
		t.Error("deployments must pause and resume")
	}
	for _, name := range []string{"replicaset", "replicationcontroller"} {
		k, _ := kindByName(name)
		if slices.Contains(k.actionIDs, "kubernetes.resource.restart") {
			t.Errorf("%s has no rolling restart", name)
		}
	}
}

func columnKeys(cols []plugin.Column) []string {
	keys := make([]string, len(cols))
	for i, c := range cols {
		keys[i] = c.Key
	}
	return keys
}

func TestPodHealthAndUsageColumnsComeBeforePlacement(t *testing.T) {
	keys := columnKeys(podColumns())
	ns := slices.Index(keys, "namespace")
	for _, k := range []string{"status", "restarts", "cpu", "memory", "age"} {
		if i := slices.Index(keys, k); i < 0 || i > ns {
			t.Errorf("%s at %d, namespace at %d: %v", k, i, ns, keys)
		}
	}
}

func TestRolloutHistoryKeepsTheRouteOrderAndNoSourceColumn(t *testing.T) {
	cfg := rolloutHistoryTab("deployment").Config.(plugin.TableConfig)
	if cfg.DefaultSort != nil {
		t.Errorf("history needs no client sort, the route lists newest first: %+v", cfg.DefaultSort)
	}
	if slices.Contains(columnKeys(cfg.Columns), "source") {
		t.Errorf("source column is noise: %v", columnKeys(cfg.Columns))
	}
}

func TestSecretDataNotesHiddenValuesAndAudit(t *testing.T) {
	secret := configDataTab(true).Config.(plugin.TableConfig)
	if !strings.Contains(secret.Note, "hidden") || !strings.Contains(secret.Note, "audit") {
		t.Errorf("secret note = %q", secret.Note)
	}
	if cm := configDataTab(false).Config.(plugin.TableConfig); cm.Note != "" {
		t.Errorf("ConfigMap values are visible, no note needed: %q", cm.Note)
	}
	for _, c := range secret.Columns {
		if c.Key == "binary" && c.Type != plugin.ColumnBool {
			t.Errorf("binary column type = %q", c.Type)
		}
	}
}

func TestSecretEditorSendsAVersionNotTheLoadedValue(t *testing.T) {
	for _, a := range configDataActions() {
		if a.ID != "kubernetes.secret.edit" {
			continue
		}
		cfg := a.Config.(plugin.CodeEditorConfig)
		if cfg.OriginalKey != "" || cfg.SaveParams["resourceVersion"] != "${record.resourceVersion}" || cfg.SaveDismiss != plugin.SaveDismissClose {
			t.Fatalf("secret editor config = %+v", cfg)
		}
		if a.Target != "${record.key} in ${record.name}" {
			t.Fatalf("target = %q", a.Target)
		}
		return
	}
	t.Fatal("kubernetes.secret.edit not declared")
}

func TestCreateActionsNameOneObjectOfTheirKind(t *testing.T) {
	want := map[string]string{
		"pod":           "Create Pod",
		"ingress":       "Create Ingress",
		"ingressclass":  "Create Ingress Class",
		"networkpolicy": "Create Network Policy",
		"endpoints":     "Create Endpoints",
		"configmap":     "Create Config Map",
		"storageclass":  "Create Storage Class",
	}
	for _, k := range kinds {
		label, ok := want[k.name]
		if !ok {
			continue
		}
		if got := createAction(k).Label; got != label {
			t.Errorf("%s: create label = %q, want %q", k.name, got, label)
		}
		delete(want, k.name)
	}
	for name := range want {
		t.Errorf("kind %q not found", name)
	}
}
