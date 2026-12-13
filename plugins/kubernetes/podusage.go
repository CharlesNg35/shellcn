package kubernetes

import (
	"context"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Pod usage comes from one metrics-server list per namespace scope, shared by
// every list and watch frame for usageTTL, so a 500-pod table costs one extra
// call rather than one per pod.
const (
	usageTTL        = 15 * time.Second
	usageMissingTTL = time.Minute
	usageTimeout    = 5 * time.Second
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
	flight  singleflight.Group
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
// Concurrent callers share one in-flight fetch, made outside the cache lock.
func (s *Session) podUsage(ctx context.Context, ns string) (map[string]podUsage, bool) {
	if s.metricsSrc != metricsServer || s.metrics == nil {
		return nil, false
	}
	c := &s.usage
	if e := c.cached(ns); e != nil {
		return e.pods, e.ok
	}
	ch := c.flight.DoChan(ns, func() (any, error) {
		e := s.fetchUsage(ctx, ns)
		c.store(ns, e)
		return e, nil
	})
	select {
	case r := <-ch:
		if e, _ := r.Val.(*usageEntry); e != nil {
			return e.pods, e.ok
		}
		return nil, false
	case <-ctx.Done():
		return nil, false
	}
}

func (c *usageCache) cached(ns string) *usageEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entries[ns]
	if e == nil {
		return nil
	}
	ttl := usageTTL
	if !e.ok {
		ttl = usageMissingTTL
	}
	if c.clock().Sub(e.at) >= ttl {
		return nil
	}
	return e
}

func (c *usageCache) store(ns string, e *usageEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[string]*usageEntry{}
	}
	c.entries[ns] = e
}

// fetchUsage lists pod metrics once. The fetch is shared, so it is detached
// from the first caller's cancellation (a user leaving mid-load can't mark
// metrics unavailable) and bounded by its own timeout. An API error or that
// timeout is cached as "unavailable", so a cluster without a working
// metrics-server isn't asked, or waited on, for every page.
func (s *Session) fetchUsage(ctx context.Context, ns string) *usageEntry {
	fetchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), usageTimeout)
	defer cancel()
	e := &usageEntry{at: s.usage.clock()}
	list, err := s.metrics.MetricsV1beta1().PodMetricses(ns).List(fetchCtx, metav1.ListOptions{})
	if err != nil {
		return e
	}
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
	return e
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
