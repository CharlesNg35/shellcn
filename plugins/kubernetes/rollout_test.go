package kubernetes

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func podTemplate(image string) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
		Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: image}}},
	}
}

func historyDeployment() (*appsv1.Deployment, []runtime.Object) {
	dep := deploymentWithRevision("3")
	dep.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}
	dep.Spec.Template = podTemplate("nginx:3")
	objs := []runtime.Object{dep}
	for i, image := range []string{"nginx:1", "nginx:2", "nginx:3"} {
		rs := replicaSet("web-"+image[len(image)-1:], string(rune('1'+i)), dep)
		rs.Labels = map[string]string{"app": "web"}
		rs.Spec.Template = podTemplate(image)
		rs.Spec.Template.Labels[appsv1.DefaultDeploymentUniqueLabelKey] = "hash"
		if i == 1 {
			rs.Annotations[changeCauseAnnotation] = "bump to 2"
		}
		objs = append(objs, &rs)
	}
	foreign := replicaSet("foreign", "9", &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "other", UID: "other"}})
	foreign.Labels = map[string]string{"app": "web"}
	return dep, append(objs, &foreign)
}

func workloadParams(kind string, extra ...string) map[string]string {
	p := map[string]string{"kind": kind, "namespace": "default", "name": "web"}
	for i := 0; i+1 < len(extra); i += 2 {
		p[extra[i]] = extra[i+1]
	}
	return p
}

func TestDeploymentHistoryListsOwnedRevisionsNewestFirst(t *testing.T) {
	_, objs := historyDeployment()
	s, _, _ := fakeSession(t, objs...)
	out, err := callRoute(t, s, RolloutHistory, workloadParams("deployment"), nil)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	rows := pageItems(t, out)
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want the 3 owned revisions", len(rows))
	}
	if rows[0]["revision"] != int64(3) || rows[0]["current"] != true || rows[0]["images"] != "nginx:3" {
		t.Fatalf("newest row = %v", rows[0])
	}
	if rows[1]["changeCause"] != "bump to 2" || rows[1]["current"] != false {
		t.Fatalf("revision 2 row = %v", rows[1])
	}
	if rows[2]["workload"] != "web" || rows[2]["workloadKind"] != "deployment" || rows[2]["namespace"] != "default" {
		t.Fatalf("rows must carry the workload identity for row actions: %v", rows[2])
	}
}

func TestDeploymentRollbackToChosenRevisionPatchesItsTemplate(t *testing.T) {
	_, objs := historyDeployment()
	s, cs, _ := fakeSession(t, objs...)
	out, err := callRoute(t, s, RolloutRollback, workloadParams("deployment", "revision", "1"), nil)
	if err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if out.(map[string]any)["revision"] != int64(1) {
		t.Fatalf("result = %v", out)
	}
	dep, err := cs.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if got := dep.Spec.Template.Spec.Containers[0].Image; got != "nginx:1" {
		t.Fatalf("image after rollback = %q, want nginx:1", got)
	}
	if _, ok := dep.Spec.Template.Labels[appsv1.DefaultDeploymentUniqueLabelKey]; ok {
		t.Fatal("the pod-template-hash label must not be copied back")
	}
}

func TestDeploymentUndoGoesToThePreviousRevision(t *testing.T) {
	_, objs := historyDeployment()
	s, cs, _ := fakeSession(t, objs...)
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("deployment"), nil); err != nil {
		t.Fatalf("undo: %v", err)
	}
	dep, _ := cs.AppsV1().Deployments("default").Get(context.Background(), "web", metav1.GetOptions{})
	if got := dep.Spec.Template.Spec.Containers[0].Image; got != "nginx:2" {
		t.Fatalf("image after undo = %q, want nginx:2", got)
	}
}

func TestRollbackRefusesTheCurrentOrAMissingRevision(t *testing.T) {
	_, objs := historyDeployment()
	s, _, _ := fakeSession(t, objs...)
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("deployment", "revision", "3"), nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("current revision: err = %v, want ErrInvalidInput", err)
	}
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("deployment", "revision", "9"), nil); !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("foreign revision: err = %v, want ErrNotFound", err)
	}
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("deployment", "revision", "x"), nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("bad revision: err = %v, want ErrInvalidInput", err)
	}
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("job"), nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("job: err = %v, want ErrInvalidInput", err)
	}
}

func controllerRevision(t *testing.T, name string, rev int64, owner metav1.Object, kind, image string) *appsv1.ControllerRevision {
	t.Helper()
	data, err := json.Marshal(map[string]any{"spec": map[string]any{"template": map[string]any{
		"$patch": "replace",
		"spec":   map[string]any{"containers": []any{map[string]any{"name": "web", "image": image}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	ctrl := true
	return &appsv1.ControllerRevision{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "default", Labels: map[string]string{"app": "web"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: kind, Name: owner.GetName(), UID: owner.GetUID(), Controller: &ctrl}},
		},
		Revision: rev,
		Data:     runtime.RawExtension{Raw: data},
	}
}

func TestStatefulSetHistoryAndRollbackUseControllerRevisions(t *testing.T) {
	sts := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: types.UID("sts-uid")},
		Spec: appsv1.StatefulSetSpec{
			Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			Template: podTemplate("redis:2"),
		},
		Status: appsv1.StatefulSetStatus{UpdateRevision: "web-b"},
	}
	s, cs, _ := fakeSession(t, sts,
		controllerRevision(t, "web-a", 1, sts, "StatefulSet", "redis:1"),
		controllerRevision(t, "web-b", 2, sts, "StatefulSet", "redis:2"),
	)
	out, err := callRoute(t, s, RolloutHistory, workloadParams("statefulset"), nil)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	rows := pageItems(t, out)
	if len(rows) != 2 || rows[0]["source"] != "web-b" || rows[0]["current"] != true || rows[1]["images"] != "redis:1" {
		t.Fatalf("rows = %v", rows)
	}
	if _, err := callRoute(t, s, RolloutRollback, workloadParams("statefulset"), nil); err != nil {
		t.Fatalf("undo: %v", err)
	}
	got, _ := cs.AppsV1().StatefulSets("default").Get(context.Background(), "web", metav1.GetOptions{})
	if img := got.Spec.Template.Spec.Containers[0].Image; img != "redis:1" {
		t.Fatalf("image after undo = %q, want redis:1", img)
	}
}

func TestDaemonSetCurrentRevisionIsTheNewest(t *testing.T) {
	ds := &appsv1.DaemonSet{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: types.UID("ds-uid")},
		Spec:       appsv1.DaemonSetSpec{Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}, Template: podTemplate("agent:2")},
	}
	s, _, _ := fakeSession(t, ds,
		controllerRevision(t, "web-a", 1, ds, "DaemonSet", "agent:1"),
		controllerRevision(t, "web-b", 2, ds, "DaemonSet", "agent:2"),
	)
	out, err := callRoute(t, s, RolloutHistory, workloadParams("daemonset"), nil)
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	rows := pageItems(t, out)
	if rows[0]["revision"] != int64(2) || rows[0]["current"] != true || rows[1]["current"] != false {
		t.Fatalf("rows = %v", rows)
	}
}

func TestPauseResumeAndSuspendPatchTheSpec(t *testing.T) {
	dep, objs := historyDeployment()
	cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default"}}
	s, _, dyn := fakeSession(t, append(objs, cj)...)
	ctx := context.Background()

	if _, err := callRoute(t, s, PauseRollout, workloadParams("deployment"), nil); err != nil {
		t.Fatalf("pause: %v", err)
	}
	k, _ := kindByName("deployment")
	got, _ := dyn.Resource(k.gvr).Namespace("default").Get(ctx, dep.Name, metav1.GetOptions{})
	if paused, _, _ := unstructured.NestedBool(got.Object, "spec", "paused"); !paused {
		t.Fatal("deployment not paused")
	}
	if _, err := callRoute(t, s, ResumeRollout, workloadParams("deployment"), nil); err != nil {
		t.Fatalf("resume: %v", err)
	}
	got, _ = dyn.Resource(k.gvr).Namespace("default").Get(ctx, dep.Name, metav1.GetOptions{})
	if paused, _, _ := unstructured.NestedBool(got.Object, "spec", "paused"); paused {
		t.Fatal("deployment still paused")
	}
	if _, err := callRoute(t, s, PauseRollout, workloadParams("statefulset"), nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("pause statefulset: err = %v", err)
	}

	if _, err := callRoute(t, s, SuspendCronJob, workloadParams("cronjob"), nil); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	ck, _ := kindByName("cronjob")
	got, _ = dyn.Resource(ck.gvr).Namespace("default").Get(ctx, "web", metav1.GetOptions{})
	if suspended, _, _ := unstructured.NestedBool(got.Object, "spec", "suspend"); !suspended {
		t.Fatal("cronjob not suspended")
	}
}

func TestCronJobJobsListsOnlyOwnedJobs(t *testing.T) {
	cj := &batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "default", UID: "cj-uid"}}
	owned := jobFromCronJob(cj)
	owned.Name = "web-1"
	stray := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "stray", Namespace: "default"}}
	s, _, _ := fakeSession(t, cj, owned, stray)
	out, err := callRoute(t, s, CronJobJobs, workloadParams("cronjob"), nil)
	if err != nil {
		t.Fatalf("jobs: %v", err)
	}
	rows := pageItems(t, out)
	if len(rows) != 1 || rows[0]["name"] != "web-1" {
		t.Fatalf("rows = %v", rows)
	}
	if ref, ok := rows[0][plugin.RowRef].(plugin.ResourceIdentity); !ok || ref.Kind != "job" {
		t.Fatalf("job rows must navigate to the Job detail: %v", rows[0][plugin.RowRef])
	}
}
