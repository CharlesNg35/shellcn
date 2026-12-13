package kubernetes

import "testing"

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
