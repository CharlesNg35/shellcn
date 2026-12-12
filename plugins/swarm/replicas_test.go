package swarm

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/dockerengine"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestServiceOverviewShowsWhyReplicaCountIsUnknown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch dockerAPIPath(r.URL.Path) {
		case "/_ping":
			w.Header().Set("Api-Version", "1.54")
			_, _ = w.Write([]byte("OK"))
		case "/services/svc1":
			_ = json.NewEncoder(w).Encode(fakeService())
		case "/services":
			w.WriteHeader(http.StatusInternalServerError)
			_ = json.NewEncoder(w).Encode(map[string]string{"message": "task store unavailable"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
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
	defer func() { _ = sess.Close() }()

	overview, err := serviceOverview(plugin.NewRequestContext(context.Background(), plugin.User{ID: "u"}, sess, map[string]string{"id": "svc1"}, url.Values{}, nil))
	if err != nil {
		t.Fatalf("service overview should still render: %v", err)
	}
	got := fmt.Sprint(overview.(dockerengine.Row)["replicas"])
	if !strings.HasPrefix(got, "— (") || !strings.Contains(got, "task store unavailable") {
		t.Fatalf("replicas = %q, want a dash with the reason instead of 0/3", got)
	}
}
