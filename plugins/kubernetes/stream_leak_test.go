package kubernetes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// heldWatch answers a watch request with one ADDED event and then holds the
// response open until the client goes away, like a quiet apiserver watch.
func heldWatch(object obj) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("watch") == "" {
			writeJSON(w, object)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(obj{"type": "ADDED", "object": object})
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		<-r.Context().Done()
	}
}

func followedLog(w http.ResponseWriter, r *http.Request) {
	flusher, _ := w.(http.Flusher)
	for {
		if _, err := io.WriteString(w, "tick\n"); err != nil {
			return
		}
		if flusher != nil {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func detailTabCluster(t *testing.T) plugin.Session {
	t.Helper()
	deployment := obj{
		"apiVersion": "apps/v1", "kind": "Deployment",
		"metadata": obj{"name": "web", "namespace": "default", "uid": "d1", "resourceVersion": "1"},
		"spec":     obj{"selector": obj{"matchLabels": obj{"app": "web"}}},
	}
	event := obj{
		"apiVersion": "v1", "kind": "Event",
		"metadata":       obj{"name": "web.1", "namespace": "default", "uid": "e1", "resourceVersion": "1"},
		"involvedObject": obj{"name": "web"}, "reason": "ScalingReplicaSet", "type": "Normal",
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/apis/apps/v1/namespaces/default/deployments/web", heldWatch(deployment))
	mux.HandleFunc("/apis/apps/v1/namespaces/default/deployments", heldWatch(deployment))
	mux.HandleFunc("/api/v1/namespaces/default/events", heldWatch(event))
	mux.HandleFunc("/api/v1/namespaces/default/pods", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"apiVersion": "v1", "kind": "PodList", "items": []obj{{
			"metadata": obj{"name": "web-1", "namespace": "default"},
			"spec":     obj{"containers": []obj{{"name": "app"}}},
		}}})
	})
	mux.HandleFunc("/api/v1/namespaces/default/pods/web-1/log", followedLog)
	return connectTo(t, mux)
}

// Cycling a resource's detail tabs opens and closes the same streams over and
// over; every one must give back its goroutines (handler, hub feed, upstream
// watch or log follow) once its client leaves.
func TestDetailTabStreamsReleaseGoroutinesAcrossCycles(t *testing.T) {
	sess := detailTabCluster(t)
	params := map[string]string{"kind": "deployment", "namespace": "default", "name": "web"}
	streams := []struct {
		name string
		run  plugin.StreamHandler
	}{
		{"events", WatchEvents},
		{"object", WatchObject},
		{"yaml", WatchObjectYAML},
		{"workload logs", WorkloadLogsStream},
	}

	cycle := func(run plugin.StreamHandler) {
		ctx, cancel := context.WithCancel(context.Background())
		cc := &captureClient{ctx: ctx}
		rcx := plugin.NewRequestContext(ctx, plugin.User{ID: "u1"}, sess, params, nil, nil)
		done := make(chan error, 1)
		go func() { done <- run(rcx, cc) }()
		deadline := time.Now().Add(2 * time.Second)
		for cc.snapshot() == "" && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("stream returned %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("stream still running after its client left")
		}
	}

	for _, s := range streams {
		t.Run(s.name, func(t *testing.T) {
			cycle(s.run)
			baseline := settledGoroutines(0)
			for range 30 {
				cycle(s.run)
			}
			if n := settledGoroutines(baseline + 3); n > baseline+3 {
				t.Fatalf("goroutines %d after 30 open/close cycles, baseline %d", n, baseline)
			}
			if n := liveFeeds(sess); n != 0 {
				t.Fatalf("%d upstream watches still open after every client left", n)
			}
		})
	}
}

// settledGoroutines waits up to 3s for the goroutine count to fall to at most
// want (0 waits a moment for in-flight teardown) and returns the last count.
func settledGoroutines(want int) int {
	deadline := time.Now().Add(3 * time.Second)
	if want == 0 {
		deadline = time.Now().Add(200 * time.Millisecond)
	}
	n := runtime.NumGoroutine()
	for time.Now().Before(deadline) && (want == 0 || n > want) {
		time.Sleep(20 * time.Millisecond)
		n = runtime.NumGoroutine()
	}
	return n
}

func liveFeeds(sess plugin.Session) int {
	hub := sess.(*Session).liveHub()
	hub.mu.Lock()
	defer hub.mu.Unlock()
	return len(hub.feeds)
}
