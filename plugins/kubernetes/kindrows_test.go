package kubernetes

import (
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestNodeRowSchedulingState(t *testing.T) {
	ready := obj{
		"spec":   obj{"unschedulable": true},
		"status": obj{"conditions": []any{obj{"type": "Ready", "status": "True"}}},
	}
	row := nodeRow(ready)
	if row["unschedulable"] != true {
		t.Fatalf("cordoned node should expose unschedulable=true: %+v", row)
	}
	if row["status"] != "Ready,SchedulingDisabled" {
		t.Fatalf("cordoned status = %v, want Ready,SchedulingDisabled", row["status"])
	}

	schedulable := obj{"status": obj{"conditions": []any{obj{"type": "Ready", "status": "True"}}}}
	if r := nodeRow(schedulable); r["unschedulable"] != false || r["status"] != "Ready" {
		t.Fatalf("schedulable node row = %+v", r)
	}
}

func TestDeploymentStatusFollowsTheRollout(t *testing.T) {
	cond := func(typ, status, reason string) any {
		return obj{"type": typ, "status": status, "reason": reason}
	}
	dep := func(paused bool, want, replicas, updated, available int64, conds ...any) obj {
		return obj{
			"spec":   obj{"replicas": want, "paused": paused},
			"status": obj{"replicas": replicas, "updatedReplicas": updated, "availableReplicas": available, "readyReplicas": available, "conditions": conds},
		}
	}
	complete := cond("Progressing", "True", "NewReplicaSetAvailable")
	cases := []struct {
		name string
		o    obj
		want string
	}{
		{"finished rollout", dep(false, 2, 2, 2, 2, cond("Available", "True", "MinimumReplicasAvailable"), complete), "Available"},
		{"rolling", dep(false, 2, 3, 1, 2, cond("Progressing", "True", "ReplicaSetUpdated")), "Progressing"},
		{"old pods left", dep(false, 2, 3, 2, 2, complete), "Progressing"},
		{"deadline", dep(false, 2, 2, 1, 1, cond("Progressing", "False", "ProgressDeadlineExceeded")), "Failed"},
		{"replica failure", dep(false, 2, 0, 0, 0, cond("ReplicaFailure", "True", "FailedCreate")), "Failed"},
		{"down", dep(false, 2, 2, 2, 0, complete), "Unavailable"},
		{"paused", dep(true, 2, 3, 1, 2), "Paused"},
		{"scaled to zero", dep(false, 0, 0, 0, 0, complete), "Available"},
	}
	for _, c := range cases {
		if got := deploymentRow(c.o)["status"]; got != c.want {
			t.Errorf("%s: status = %v, want %s", c.name, got, c.want)
		}
	}
	if deploymentRow(dep(true, 1, 1, 1, 1))["paused"] != true {
		t.Error("rows must expose paused for the pause/resume actions")
	}
}

func TestContainerRowsDescribeStateAndLastTermination(t *testing.T) {
	pod := obj{
		"spec": obj{
			"initContainers": []any{obj{"name": "init", "image": "busybox"}},
			"containers": []any{
				obj{
					"name": "web", "image": "nginx", "ports": []any{obj{"containerPort": int64(80), "name": "http"}},
					"resources": obj{"requests": obj{"cpu": "100m"}, "limits": obj{"memory": "128Mi"}},
				},
				obj{"name": "new", "image": "app"},
			},
		},
		"status": obj{
			"initContainerStatuses": []any{obj{"name": "init", "state": obj{"terminated": obj{"reason": "Completed", "exitCode": int64(0), "finishedAt": "2026-01-01T00:00:00Z"}}}},
			"containerStatuses": []any{obj{
				"name": "web", "ready": true, "restartCount": int64(3),
				"state":     obj{"running": obj{"startedAt": "2026-01-01T00:01:00Z"}},
				"lastState": obj{"terminated": obj{"reason": "OOMKilled", "exitCode": int64(137)}},
			}},
		},
	}
	rows := containerRows(pod)
	if len(rows) != 3 {
		t.Fatalf("rows = %v", rows)
	}
	if rows[0]["type"] != "init" || rows[0]["state"] != "Completed" {
		t.Errorf("init row = %v", rows[0])
	}
	web := rows[1]
	if web["state"] != "Running" || web["lastState"] != "OOMKilled (exit 137)" || web["restarts"] != int64(3) ||
		web["ports"] != "http:80/tcp" || web["cpu"] != "100m / —" || web["memory"] != "— / 128Mi" || web["since"] != "2026-01-01T00:01:00Z" {
		t.Errorf("web row = %v", web)
	}
	if rows[2]["state"] != "Waiting" || rows[2]["ready"] != false {
		t.Errorf("container without status = %v", rows[2])
	}
}

func TestNodeConditionsJudgeHealth(t *testing.T) {
	node := obj{"status": obj{"conditions": []any{
		obj{"type": "MemoryPressure", "status": "False"},
		obj{"type": "DiskPressure", "status": "True"},
		obj{"type": "Ready", "status": "True"},
		obj{"type": "PIDPressure", "status": "Unknown"},
	}}}
	want := []string{"Healthy", "Unhealthy", "Healthy", "Unknown"}
	for i, r := range conditionRows(node) {
		if r["health"] != want[i] {
			t.Errorf("%v: health = %v, want %s", r["type"], r["health"], want[i])
		}
	}
	tainted := obj{"spec": obj{"taints": []any{obj{"key": "dedicated", "value": "gpu", "effect": "NoSchedule"}, obj{"key": "node.kubernetes.io/unschedulable", "effect": "NoSchedule"}}}}
	if got := nodeTaints(tainted); got != "dedicated=gpu:NoSchedule, node.kubernetes.io/unschedulable:NoSchedule" {
		t.Errorf("taints = %q", got)
	}
}

func TestEventRowLinksItsObject(t *testing.T) {
	event, _ := kindByName("event")
	row := kindRow(event, obj{
		"type": "Warning", "reason": "BackOff",
		"involvedObject": obj{"apiVersion": "v1", "kind": "Pod", "name": "web-1", "namespace": "shop", "uid": "u-1"},
	})
	links, _ := row[plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	want := plugin.ResourceIdentity{Kind: "pod", Name: "web-1", Namespace: "shop", UID: "u-1"}
	if links["object"] != want {
		t.Fatalf("object link = %#v, want %#v", links["object"], want)
	}
	cluster := kindRow(event, obj{"involvedObject": obj{"apiVersion": "v1", "kind": "Node", "name": "n1", "namespace": "default", "uid": "u-2"}})
	clusterLinks, _ := cluster[plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	if got := clusterLinks["object"]; got.Kind != "node" || got.Namespace != "" {
		t.Fatalf("a cluster-scoped object must link without a namespace: %#v", got)
	}
	deploy := kindRow(event, obj{"involvedObject": obj{"apiVersion": "apps/v1", "kind": "Deployment", "name": "web", "namespace": "shop"}})
	if got := deploy[plugin.RowLinks].(map[string]plugin.ResourceIdentity)["object"]; got.Kind != "deployment" {
		t.Fatalf("a grouped built-in kind must link: %#v", got)
	}
	knative := kindRow(event, obj{"involvedObject": obj{"apiVersion": "serving.knative.dev/v1", "kind": "Service", "name": "web", "namespace": "shop"}})
	if _, linked := knative[plugin.RowLinks]; linked {
		t.Fatalf("a custom resource sharing a built-in Kind must not link to the built-in: %#v", knative)
	}
	unknown := kindRow(event, obj{"involvedObject": obj{"kind": "Widget", "name": "w"}})
	if _, linked := unknown[plugin.RowLinks]; linked {
		t.Fatalf("an unmanaged kind must stay plain text: %#v", unknown)
	}
}
