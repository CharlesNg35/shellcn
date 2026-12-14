package swarm

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/dockerengine"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type payloadDaemon struct {
	mu      sync.Mutex
	bodies  map[string]map[string]any
	queries map[string]string
}

func newPayloadDaemon(t *testing.T) (*payloadDaemon, func(map[string]string, string) *plugin.RequestContext) {
	t.Helper()
	d := &payloadDaemon{bodies: map[string]map[string]any{}, queries: map[string]string{}}
	service := map[string]any{
		"ID": "svc1", "Version": map[string]any{"Index": 7},
		"Spec": map[string]any{"Name": "web", "TaskTemplate": map[string]any{
			"ForceUpdate": 2,
			"ContainerSpec": map[string]any{
				"Image":   "nginx",
				"Secrets": []map[string]any{{"SecretID": "sec1", "SecretName": "db_pass"}},
				"Configs": []map[string]any{{"ConfigID": "cfg1", "ConfigName": "nginx_conf"}},
			},
		}},
	}
	node := map[string]any{"ID": "node1", "Version": map[string]any{"Index": 3}, "Spec": map[string]any{"Role": "worker", "Availability": "active"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := dockerAPIPath(r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			d.mu.Lock()
			d.bodies[p] = body
			d.queries[p] = r.URL.RawQuery
			d.mu.Unlock()
		}
		switch p {
		case "/_ping":
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
		case "/services":
			_ = json.NewEncoder(w).Encode([]any{service})
		case "/services/svc1":
			_ = json.NewEncoder(w).Encode(service)
		case "/services/svc1/update", "/nodes/node1/update":
			_ = json.NewEncoder(w).Encode(map[string]any{})
		case "/nodes/node1":
			_ = json.NewEncoder(w).Encode(node)
		case "/secrets":
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"ID": "sec1", "CreatedAt": "2026-01-02T03:04:05Z", "Spec": map[string]any{"Name": "db_pass", "Labels": map[string]string{stackNamespaceLabel: "shop"}}},
				map[string]any{"ID": "sec2", "Spec": map[string]any{"Name": "unused"}},
			})
		case "/configs":
			_ = json.NewEncoder(w).Encode([]any{map[string]any{"ID": "cfg1", "Spec": map[string]any{"Name": "nginx_conf", "Data": "c2VydmVyIHt9"}}})
		case "/configs/create":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"ID": "cfg9"})
		case "/configs/cfg1":
			_ = json.NewEncoder(w).Encode(map[string]any{"ID": "cfg1", "Spec": map[string]any{"Name": "nginx_conf", "Data": "c2VydmVyIHt9"}})
		case "/secrets/create":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"ID": "sec9"})
		default:
			t.Errorf("unexpected docker request %s %s", r.Method, p)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	sess, err := Connect(context.Background(), plugin.ConnectConfig{
		Transport: plugin.TransportAgent,
		Config:    map[string]any{"endpoint_type": "tcp", "host": host, "port": mustPort(t, port)},
		Net:       directNet{},
	})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close() })
	return d, func(params map[string]string, body string) *plugin.RequestContext {
		return plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, params, url.Values{}, []byte(body))
	}
}

func TestSecretsAndConfigsShowTheirServicesButNeverSecretData(t *testing.T) {
	d, rc := newPayloadDaemon(t)
	res, err := listSecrets(rc(nil, ""))
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}
	rows := res.(plugin.Page[dockerengine.Row]).Items
	if len(rows) != 2 || rows[0]["usedBy"] != "web" || rows[0]["stack"] != "shop" || rows[1]["services"] != 0 {
		t.Fatalf("secret rows = %+v", rows)
	}
	for _, r := range rows {
		if _, ok := r["data"]; ok {
			t.Fatalf("secret row leaks data: %+v", r)
		}
	}
	if ref, ok := plugin.RefOf(rows[0]); !ok || ref.Kind != "secret" || ref.UID == "" {
		t.Fatalf("secret row ref = %+v (%v), want its identity in the row envelope", ref, ok)
	}
	cfg, err := configOverview(rc(map[string]string{"id": "cfg1"}, ""))
	if err != nil {
		t.Fatalf("config overview: %v", err)
	}
	if row := cfg.(dockerengine.Row); row["data"] != "server {}" || row["usedBy"] != "web" {
		t.Fatalf("config overview = %+v, want decoded data used by web", row)
	}
	if ref, ok := plugin.RefOf(cfg.(dockerengine.Row)); !ok || ref != (plugin.ResourceIdentity{Kind: "config", Name: ref.Name, UID: "cfg1"}) {
		t.Fatalf("config row ref = %+v (%v), want its identity in the row envelope", ref, ok)
	}

	if _, err := createSecret(rc(nil, `{"name":"api_key","data":"s3cr3t","labels":{"team":"ops"}}`)); err != nil {
		t.Fatalf("create secret: %v", err)
	}
	body := d.bodies["/secrets/create"]
	if body["Name"] != "api_key" || body["Data"] != "czNjcjN0" {
		t.Fatalf("secret create body = %+v, want name and base64 data", body)
	}
	if _, err := createSecret(rc(nil, `{"name":"x","data":""}`)); err == nil {
		t.Fatal("creating a secret without data should fail")
	}

	res, err = listConfigs(rc(nil, ""))
	if err != nil {
		t.Fatalf("list configs: %v", err)
	}
	if rows := res.(plugin.Page[dockerengine.Row]).Items; len(rows) != 1 || rows[0]["name"] != "nginx_conf" || rows[0]["usedBy"] != "web" {
		t.Fatalf("config rows = %+v, want nginx_conf used by web", rows)
	}
	created, err := createConfig(rc(nil, `{"name":"site","data":"x"}`))
	if err != nil {
		t.Fatalf("create config: %v", err)
	}
	if created.(map[string]any)["id"] != "cfg9" || d.bodies["/configs/create"]["Name"] != "site" {
		t.Fatalf("config create = %+v, body %+v", created, d.bodies["/configs/create"])
	}
}

func TestNodeAvailabilityAndServiceRestartUpdateTheSpec(t *testing.T) {
	d, rc := newPayloadDaemon(t)
	if _, err := setNodeAvailability(rc(map[string]string{"id": "node1", "availability": "drain"}, "")); err != nil {
		t.Fatalf("drain: %v", err)
	}
	if got := d.bodies["/nodes/node1/update"]["Availability"]; got != "drain" {
		t.Fatalf("node update availability = %v, want drain", got)
	}
	if d.queries["/nodes/node1/update"] != "version=3" {
		t.Fatalf("node update query = %q, want the inspected version", d.queries["/nodes/node1/update"])
	}
	if _, err := setNodeAvailability(rc(map[string]string{"id": "node1", "availability": "gone"}, "")); err == nil {
		t.Fatal("an unknown availability should be rejected")
	}

	if _, err := restartService(rc(map[string]string{"id": "svc1"}, "")); err != nil {
		t.Fatalf("restart: %v", err)
	}
	tmpl, _ := d.bodies["/services/svc1/update"]["TaskTemplate"].(map[string]any)
	if tmpl["ForceUpdate"] != 3.0 {
		t.Fatalf("restart ForceUpdate = %v, want 3", tmpl["ForceUpdate"])
	}
}
