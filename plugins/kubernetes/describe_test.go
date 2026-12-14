package kubernetes

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func describeMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/api", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIVersions", "versions": []any{"v1"}})
	})
	mux.HandleFunc("/apis", func(w http.ResponseWriter, _ *http.Request) {
		gv := obj{"groupVersion": "example.com/v1", "version": "v1"}
		writeJSON(w, obj{"kind": "APIGroupList", "groups": []any{
			obj{"name": "example.com", "versions": []any{gv}, "preferredVersion": gv},
		}})
	})
	mux.HandleFunc("/apis/example.com/v1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIResourceList", "groupVersion": "example.com/v1", "resources": []any{
			obj{"name": "widgets", "namespaced": true, "kind": "Widget"},
		}})
	})
	mux.HandleFunc("/apis/example.com/v1/namespaces/default/widgets/w1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{
			"apiVersion": "example.com/v1", "kind": "Widget",
			"metadata": obj{"name": "w1", "namespace": "default", "uid": "u-w1"},
			"spec":     obj{"size": "large", "replicas": 3},
		})
	})
	mux.HandleFunc("/api/v1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"kind": "APIResourceList", "groupVersion": "v1", "resources": []any{
			obj{"name": "pods", "namespaced": true, "kind": "Pod"},
			obj{"name": "events", "namespaced": true, "kind": "Event"},
		}})
	})
	mux.HandleFunc("/api/v1/namespaces/default/pods/web", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{
			"apiVersion": "v1", "kind": "Pod",
			"metadata": obj{"name": "web", "namespace": "default", "uid": "u-web", "labels": obj{"app": "web"}},
			"spec": obj{"nodeName": "node-1", "containers": []any{
				obj{"name": "nginx", "image": "nginx:1.27"},
			}},
			"status": obj{"phase": "Running", "podIP": "10.0.0.7"},
		})
	})
	mux.HandleFunc("/api/v1/namespaces/default/events", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"apiVersion": "v1", "kind": "EventList", "items": []any{
			obj{
				"metadata":       obj{"name": "web.1", "namespace": "default"},
				"involvedObject": obj{"kind": "Pod", "name": "web", "namespace": "default", "uid": "u-web"},
				"type":           "Normal", "reason": "Pulled", "message": "Container image already present",
				"source": obj{"component": "kubelet"}, "count": 1,
			},
		}})
	})
	return mux
}

func TestDescribePodReadsLikeKubectl(t *testing.T) {
	sess := connectTo(t, describeMux())
	out, err := DescribeResource(rc(sess, map[string]string{"kind": "pod", "namespace": "default", "name": "web"}))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	text := out.(string)
	for _, want := range []string{"Name:", "web", "Namespace:", "default", "Node:", "node-1", "nginx:1.27", "Status:", "Running", "Events:", "Pulled"} {
		if !strings.Contains(text, want) {
			t.Errorf("describe output lacks %q:\n%s", want, text)
		}
	}
}

func TestDescribeCustomResourceUsesTheGenericDescriber(t *testing.T) {
	sess := connectTo(t, describeMux())
	out, err := DescribeResource(rc(sess, map[string]string{"kind": "crd:example.com/v1/widgets", "namespace": "default", "name": "w1"}))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	text := out.(string)
	for _, want := range []string{"Name:", "w1", "Kind:", "Widget", "Spec:", "Size:", "large", "Replicas:"} {
		if !strings.Contains(text, want) {
			t.Errorf("describe output lacks %q:\n%s", want, text)
		}
	}
}

func TestDescribeSecretShowsSizesNotValues(t *testing.T) {
	_, sess := newFakeSecret(t)
	out, err := DescribeResource(rc(sess, map[string]string{"kind": "secret", "namespace": "default", "name": "db"}))
	if err != nil {
		t.Fatalf("describe: %v", err)
	}
	text := out.(string)
	if !strings.Contains(text, "password:") || !strings.Contains(text, "6 bytes") {
		t.Fatalf("secret describe should list keys with sizes:\n%s", text)
	}
	for _, leaked := range []string{"secret", "c2VjcmV0", "admin", "YWRtaW4="} {
		if strings.Contains(text, leaked) {
			t.Fatalf("secret describe leaked %q:\n%s", leaked, text)
		}
	}
}

func TestDescribeMissingObjectIsNotFound(t *testing.T) {
	sess := connectTo(t, describeMux())
	_, err := DescribeResource(rc(sess, map[string]string{"kind": "pod", "namespace": "default", "name": "gone"}))
	if !errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestEveryKindHasADescribeTab(t *testing.T) {
	m := New().Manifest()
	// Neither is a single API object: the cluster overview and a Helm release.
	notObjects := map[string]bool{"cluster": true, helmKind: true}
	for _, rt := range m.Resources {
		if notObjects[rt.Kind] {
			continue
		}
		found := false
		for _, tab := range rt.Detail.Tabs {
			if tab.Key == "describe" && tab.Source != nil && tab.Source.RouteID == "kubernetes.resource.describe" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s detail has no describe tab", rt.Kind)
		}
	}
	for _, r := range New().Routes() {
		if r.ID == "kubernetes.resource.describe" {
			if r.Permission != permRead || r.Risk != plugin.RiskSafe {
				t.Fatalf("describe route = %+v, want read and safe", r)
			}
			return
		}
	}
	t.Fatal("no kubernetes.resource.describe route")
}
