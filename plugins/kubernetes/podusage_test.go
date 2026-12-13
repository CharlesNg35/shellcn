package kubernetes

import (
	"context"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsfake "k8s.io/metrics/pkg/client/clientset/versioned/fake"
)

func podMetrics(ns, name, cpu, mem string) *metricsv1beta1.PodMetrics {
	return &metricsv1beta1.PodMetrics{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
		Containers: []metricsv1beta1.ContainerMetrics{
			{Name: "a", Usage: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)}},
			{Name: "b", Usage: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1m"), corev1.ResourceMemory: resource.MustParse("1Mi")}},
		},
	}
}

func manyPods(n int) []runtime.Object {
	objs := make([]runtime.Object, 0, n)
	for i := range n {
		objs = append(objs, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "p" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Namespace: "live"}})
	}
	return objs
}

func TestPodListAddsUsageWithOneMetricsCall(t *testing.T) {
	pods := manyPods(60)
	s, _, dyn := fakeSession(t, pods...)
	mc := metricsfake.NewSimpleClientset()
	// The fake tracker files seeded PodMetrics under "podmetricses" while the
	// client lists "pods", so store it under the resource the client reads.
	gvr := metricsv1beta1.SchemeGroupVersion.WithResource("pods")
	if err := mc.Tracker().Create(gvr, podMetrics("live", "paa", "250m", "64Mi"), "live"); err != nil {
		t.Fatal(err)
	}
	s.metrics = mc
	s.metricsSrc = metricsServer

	params := map[string]string{"kind": "pod", "namespace": "live"}
	for range 3 {
		out, err := callRoute(t, s, ListResource, params, nil)
		if err != nil {
			t.Fatal(err)
		}
		rows := pageItems(t, out)
		var found bool
		for _, r := range rows {
			if r["name"] == "paa" {
				found = true
				if r["cpu"] != int64(251) || r["memory"] != int64(65<<20) {
					t.Fatalf("usage = %v / %v", r["cpu"], r["memory"])
				}
			} else if _, has := r["cpu"]; has {
				t.Fatalf("pod without metrics got usage: %v", r)
			}
		}
		if !found {
			t.Fatal("paa not listed")
		}
	}
	if got := countActions(mc.Actions(), "list", "pods"); got != 1 {
		t.Fatalf("metrics list calls = %d, want 1 for three page loads", got)
	}
	if got := countActions(dyn.Actions(), "list", "pods"); got != 3 {
		t.Fatalf("pod list calls = %d, want one per page load (no per-pod calls)", got)
	}
	if n := len(dyn.Actions()); n != 3 {
		t.Fatalf("dynamic client calls = %d, want 3", n)
	}
}

func countActions(actions []k8stesting.Action, verb, resource string) int {
	n := 0
	for _, a := range actions {
		if a.GetVerb() == verb && a.GetResource().Resource == resource {
			n++
		}
	}
	return n
}

func TestPodUsageDegradesWithoutMetricsServer(t *testing.T) {
	s, _, _ := fakeSession(t, manyPods(2)...)
	mc := metricsfake.NewSimpleClientset()
	mc.PrependReactor("list", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, context.DeadlineExceeded
	})
	s.metrics = mc
	s.metricsSrc = metricsServer
	now := time.Unix(0, 0)
	s.usage.now = func() time.Time { return now }

	out, err := callRoute(t, s, ListResource, map[string]string{"kind": "pod", "namespace": "live"}, nil)
	if err != nil {
		t.Fatalf("a missing metrics-server must not fail the list: %v", err)
	}
	for _, r := range pageItems(t, out) {
		if _, has := r["cpu"]; has {
			t.Fatalf("row has usage without metrics: %v", r)
		}
	}
	_, _ = callRoute(t, s, ListResource, map[string]string{"kind": "pod", "namespace": "live"}, nil)
	if got := countActions(mc.Actions(), "list", "pods"); got != 1 {
		t.Fatalf("metrics calls while unavailable = %d, want 1 (negative cache)", got)
	}
	now = now.Add(usageMissingTTL + time.Second)
	_, _ = callRoute(t, s, ListResource, map[string]string{"kind": "pod", "namespace": "live"}, nil)
	if got := countActions(mc.Actions(), "list", "pods"); got != 2 {
		t.Fatalf("metrics calls after the negative TTL = %d, want 2", got)
	}

	s.metricsSrc = metricsNone
	s.usage.mu.Lock()
	s.usage.entries = nil
	s.usage.mu.Unlock()
	_, _ = callRoute(t, s, ListResource, map[string]string{"kind": "pod", "namespace": "live"}, nil)
	if got := countActions(mc.Actions(), "list", "pods"); got != 2 {
		t.Fatal("metrics source none must not call metrics-server")
	}
}

func TestPodUsageSurvivesACancelledCaller(t *testing.T) {
	s, _, _ := fakeSession(t)
	mc := metricsfake.NewSimpleClientset()
	gvr := metricsv1beta1.SchemeGroupVersion.WithResource("pods")
	if err := mc.Tracker().Create(gvr, podMetrics("live", "paa", "250m", "64Mi"), "live"); err != nil {
		t.Fatal(err)
	}
	s.metrics = mc
	s.metricsSrc = metricsServer

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.podUsage(ctx, "live")
	usage, ok := s.podUsage(context.Background(), "live")
	if !ok || usage[usageKey("live", "paa")].cpuMilli == 0 {
		t.Fatalf("usage after a cancelled caller = %v, %v; leaving mid-load must not mark metrics unavailable", usage, ok)
	}
}
