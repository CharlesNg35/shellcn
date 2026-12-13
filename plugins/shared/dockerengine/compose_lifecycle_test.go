package dockerengine

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func composeMember(id, project, state string) map[string]any {
	c := summaryContainer(id, id, state, "img", nil, nil)
	c["Labels"] = map[string]string{ComposeProjectLabel: project, "com.docker.compose.service": id}
	return c
}

func composeDaemon(t *testing.T, failing string) (*countingDaemon, *Session) {
	t.Helper()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	routes := map[string]any{
		"/containers/json": []map[string]any{
			composeMember("web", "shop", "running"),
			composeMember("db", "shop", "exited"),
			composeMember("other", "blog", "running"),
		},
	}
	for _, id := range []string{"web", "db"} {
		for _, op := range []string{"start", "stop", "restart"} {
			routes["POST /containers/"+id+"/"+op] = ok
		}
	}
	if failing != "" {
		routes["POST /containers/"+failing+"/stop"] = func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"cannot stop"}`))
		}
	}
	return newCountingDaemon(t, routes)
}

func TestComposeLifecycleActsOnEveryProjectMemberOnly(t *testing.T) {
	for _, tc := range []struct {
		op string
		h  plugin.Handler
	}{{"start", ComposeUp}, {"stop", ComposeStop}, {"restart", ComposeRestart}} {
		d, s := composeDaemon(t, "")
		res, err := tc.h(rcFor(s, map[string]string{"project": "shop"}))
		if err != nil {
			t.Fatalf("%s: %v", tc.op, err)
		}
		if got := res.(ComposeResult); !got.OK || got.Affected != 2 || got.Succeeded != 2 {
			t.Fatalf("%s result = %+v, want 2 of 2", tc.op, got)
		}
		for _, id := range []string{"web", "db"} {
			if d.count("POST /containers/"+id+"/"+tc.op) != 1 {
				t.Fatalf("%s did not reach %s", tc.op, id)
			}
		}
		if d.count("POST /containers/other/"+tc.op) != 0 {
			t.Fatalf("%s touched another project's container", tc.op)
		}
	}
}

func TestComposeStopReportsAPartialFailure(t *testing.T) {
	_, s := composeDaemon(t, "db")
	_, err := ComposeStop(rcFor(s, map[string]string{"project": "shop"}))
	if err == nil || !strings.Contains(err.Error(), "could not stop 1 of 2 containers") {
		t.Fatalf("err = %v, want a 1 of 2 stop failure", err)
	}
}

func TestComposeLifecycleRoutesAndActionsShowOnlyWhatTheProjectStateAllows(t *testing.T) {
	e := Engine{Prefix: "docker", Title: "Docker"}
	routes := map[string]plugin.Route{}
	for _, r := range e.Routes() {
		routes[r.ID] = r
	}
	for id, want := range map[string]plugin.RiskLevel{"compose.up": plugin.RiskWrite, "compose.stop": plugin.RiskWrite, "compose.restart": plugin.RiskWrite, "compose.down": plugin.RiskDestructive} {
		r, ok := routes["docker."+id]
		if !ok || r.Risk != want || r.AuditEvent != "docker."+id || r.Permission == "" {
			t.Fatalf("route %s = %+v, want risk %s with permission and audit", id, r, want)
		}
	}
	if !routes["docker.compose.down"].Critical || routes["docker.compose.stop"].Critical {
		t.Fatal("only compose down is critical")
	}

	enabled := map[string][]string{}
	for _, a := range e.Actions() {
		if strings.HasPrefix(a.ID, "docker.compose.") && a.VisibleWhen != nil {
			enabled[a.ID] = a.VisibleWhen.AllOf[0].Value.([]string)
		}
	}
	want := map[string][]string{
		"docker.compose.up":      {ComposeStopped, ComposePartial},
		"docker.compose.stop":    {ComposeRunning, ComposePartial},
		"docker.compose.restart": {ComposeRunning, ComposePartial},
	}
	for id, states := range want {
		if !slices.Equal(enabled[id], states) {
			t.Fatalf("%s shown in %v, want %v", id, enabled[id], states)
		}
	}
	if _, gated := enabled["docker.compose.down"]; gated {
		t.Fatal("compose down stays available in every state")
	}
	res := e.composeResource()
	if res.Detail.Header.StatusField != "status" || len(res.Actions.Detail) != 4 {
		t.Fatalf("compose header = %+v, detail actions = %v", res.Detail.Header, res.Actions.Detail)
	}
}

func TestComposeRowReadsWhereTheProjectWasStartedFrom(t *testing.T) {
	member := func(id, project string, labels map[string]string) container.Summary {
		l := map[string]string{ComposeProjectLabel: project}
		for k, v := range labels {
			l[k] = v
		}
		return container.Summary{ID: id, State: "running", Labels: l}
	}
	fromFile := map[string]string{
		ComposeWorkingDirLabel:  "/srv/shop",
		ComposeConfigFilesLabel: "/srv/shop/compose.yaml,/srv/shop/compose.override.yaml",
	}
	rows := composeRowsFromContainers([]container.Summary{
		member("extra", "shop", nil),
		member("web", "shop", fromFile),
		member("solo", "bare", nil),
	})
	byName := map[string]Row{}
	for _, r := range rows {
		byName[r["name"].(string)] = r
	}
	if got := byName["shop"]; got["workingDir"] != "/srv/shop" || got["config"] != fromFile[ComposeConfigFilesLabel] {
		t.Fatalf("shop = %v, want the working dir and config files from its labelled member", got)
	}
	if got := byName["bare"]; got["workingDir"] != "" || got["config"] != "" {
		t.Fatalf("bare = %v, want empty working dir and config when no member carries them", got)
	}
}
