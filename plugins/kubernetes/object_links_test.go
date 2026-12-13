package kubernetes

import (
	"net/http"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestResourceOverviewLinksOwnerAndNode(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/web-1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{
			"apiVersion": "v1", "kind": "Pod",
			"metadata": obj{
				"name": "web-1", "namespace": "default", "uid": "u1",
				"ownerReferences": []any{
					obj{"apiVersion": "v1", "kind": "ConfigMap", "name": "not-controller", "uid": "cm1"},
					obj{"apiVersion": "apps/v1", "kind": "ReplicaSet", "name": "web-7c9", "uid": "rs1", "controller": true},
				},
			},
			"spec": obj{"nodeName": "node-a"},
		})
	})
	mux.HandleFunc("/api/v1/nodes/node-a", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"apiVersion": "v1", "kind": "Node", "metadata": obj{"name": "node-a", "uid": "n1"}})
	})
	sess := connectTo(t, mux)

	out, err := ResourceOverview(rc(sess, map[string]string{"kind": "pod", "namespace": "default", "name": "web-1"}))
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	row := out.(Row)
	if row["controlledBy"] != "ReplicaSet/web-7c9" {
		t.Fatalf("controlledBy = %v", row["controlledBy"])
	}
	links, _ := row[plugin.RowLinks].(map[string]plugin.ResourceIdentity)
	want := plugin.ResourceIdentity{Kind: "replicaset", Namespace: "default", Name: "web-7c9", UID: "rs1"}
	if links["controlledBy"] != want {
		t.Fatalf("controlledBy link = %+v, want %+v", links["controlledBy"], want)
	}
	if links["node"] != (plugin.ResourceIdentity{Kind: "node", Name: "node-a", UID: "n1"}) {
		t.Fatalf("node link = %+v", links["node"])
	}
}

func TestResourceOverviewSkipsUnknownNodeLink(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/namespaces/default/pods/web-1", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"apiVersion": "v1", "kind": "Pod", "metadata": obj{"name": "web-1", "namespace": "default", "uid": "u1"}, "spec": obj{"nodeName": "gone"}})
	})
	sess := connectTo(t, mux)
	out, err := ResourceOverview(rc(sess, map[string]string{"kind": "pod", "namespace": "default", "name": "web-1"}))
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if links, ok := out.(Row)[plugin.RowLinks].(map[string]plugin.ResourceIdentity); ok && links["node"].Name != "" {
		t.Fatalf("unexpected node link %+v", links["node"])
	}
}

func TestOverviewDetailShowsRelations(t *testing.T) {
	for _, cfg := range []plugin.ObjectDetailConfig{podOverviewDetailConfig(), genericOverviewDetailConfig(), overviewDetailConfig(kind{name: "deployment"})} {
		found := false
		for _, s := range cfg.Sections {
			for _, f := range s.Fields {
				if f.Key == "controlledBy" {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("overview detail does not show controlledBy")
		}
	}
}
