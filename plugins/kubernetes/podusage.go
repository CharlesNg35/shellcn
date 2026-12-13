package kubernetes

import (
	"context"
	"sync"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Pod usage comes from one metrics-server list per namespace scope, shared by
// every list and watch frame for usageTTL, so a 500-pod table costs one extra
// call rather than one per pod.
const (
	usageTTL        = 15 * time.Second
	usageMissingTTL = time.Minute
)

type podUsage struct {
	cpuMilli int64
	memBytes int64
}

type usageEntry struct {
	at   time.Time
	ok   bool
	pods map[string]podUsage
}

type usageCache struct {
	mu      sync.Mutex
	entries map[string]*usageEntry
	now     func() time.Time
}

func (c *usageCache) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func usageKey(namespace, name string) string { return namespace + "/" + name }

// podUsage returns CPU and memory per pod in ns ("" for all namespaces), or
// ok=false when metrics-server is not the source or does not answer.
func (s *Session) podUsage(ctx context.Context, ns string) (map[string]podUsage, bool) {
	if s.metricsSrc != metricsServer || s.metrics == nil {
		return nil, false
	}
	c := &s.usage
	c.mu.Lock()
	defer c.mu.Unlock()
	if e := c.entries[ns]; e != nil {
		ttl := usageTTL
		if !e.ok {
			ttl = usageMissingTTL
		}
		if c.clock().Sub(e.at) < ttl {
			return e.pods, e.ok
		}
	}
	e := &usageEntry{at: c.clock()}
	list, err := s.metrics.MetricsV1beta1().PodMetricses(ns).List(ctx, metav1.ListOptions{})
	if err == nil {
		e.ok = true
		e.pods = make(map[string]podUsage, len(list.Items))
		for i := range list.Items {
			pm := &list.Items[i]
			var u podUsage
			for _, ct := range pm.Containers {
				u.cpuMilli += ct.Usage.Cpu().MilliValue()
				u.memBytes += ct.Usage.Memory().Value()
			}
			e.pods[usageKey(pm.Namespace, pm.Name)] = u
		}
	}
	if c.entries == nil {
		c.entries = map[string]*usageEntry{}
	}
	c.entries[ns] = e
	return e.pods, e.ok
}

// addPodUsage fills the cpu and memory cells of pod rows; rows stay without
// them when no metrics are available, which the table shows as empty.
func (s *Session) addPodUsage(ctx context.Context, ns string, rows ...Row) {
	usage, ok := s.podUsage(ctx, ns)
	if !ok {
		return
	}
	for _, row := range rows {
		namespace, _ := row["namespace"].(string)
		name, _ := row["name"].(string)
		if u, found := usage[usageKey(namespace, name)]; found {
			row["cpu"] = u.cpuMilli
			row["memory"] = u.memBytes
		}
	}
}
