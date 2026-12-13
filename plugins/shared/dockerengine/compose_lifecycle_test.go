package dockerengine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func composeFixture(id, project, state string) map[string]any {
	c := summaryContainer(id, id, state, "img", nil, nil)
	c["Labels"] = map[string]string{ComposeProjectLabel: project, "com.docker.compose.service": id}
	return c
}

func composeDaemon(t *testing.T, failing string) (*countingDaemon, *Session) {
	t.Helper()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	routes := map[string]any{
		"/containers/json": []map[string]any{
			composeFixture("web", "shop", "running"),
			composeFixture("db", "shop", "exited"),
			composeFixture("other", "blog", "running"),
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

func TestComposeStopReportsAndAuditsAPartialFailureByContainer(t *testing.T) {
	_, s := composeDaemon(t, "db")
	rc := rcFor(s, map[string]string{"project": "shop"})
	res, err := ComposeStop(rc)
	if !errors.Is(err, plugin.ErrConflict) || !strings.Contains(err.Error(), "could not stop 1 of 2 containers: db (internal error)") {
		t.Fatalf("err = %v, want a conflict naming db with only the public text of its failure", err)
	}
	if got := res.(ComposeResult); got.OK || got.Affected != 2 || got.Succeeded != 1 {
		t.Fatalf("result = %+v, want 1 of 2 and not ok", got)
	}
	audit := rc.AuditDetails()
	if audit["done"] != "1: web" || audit["failed"] != "1: db (cannot stop)" {
		t.Fatalf("audit = %v, want web done and db failed with the daemon's own reason", audit)
	}
}

func composeStopWith(t *testing.T, web, db func(http.ResponseWriter, *http.Request)) (*plugin.RequestContext, error) {
	t.Helper()
	_, s := newCountingDaemon(t, map[string]any{
		"/containers/json":          []map[string]any{composeFixture("web", "shop", "running"), composeFixture("db", "shop", "running")},
		"POST /containers/web/stop": web,
		"POST /containers/db/stop":  db,
	})
	rc := rcFor(s, map[string]string{"project": "shop"})
	_, err := ComposeStop(rc)
	return rc, err
}

func answer(code int, msg string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		if msg != "" {
			_, _ = w.Write([]byte(`{"message":"` + msg + `"}`))
		}
	}
}

func TestComposeKeepsADaemonInternalErrorOutOfTheClientText(t *testing.T) {
	const secret = "INTERNAL-DETAIL /var/lib/docker/overlay2/abc"
	rc, err := composeStopWith(t, answer(http.StatusNoContent, ""), answer(http.StatusInternalServerError, secret))
	msg, _ := plugin.PublicError(err, nil)
	if strings.Contains(msg, "INTERNAL-DETAIL") || strings.Contains(msg, "/var/lib/docker") || !strings.Contains(msg, "db (internal error)") {
		t.Fatalf("client text = %q, want db's failure without the daemon's internal text", msg)
	}
	if !strings.Contains(rc.AuditDetails()["failed"], secret) {
		t.Fatalf("audit = %v, want the daemon's full text kept for operators", rc.AuditDetails())
	}
}

func TestComposeRunWhereEveryContainerFailedTheSameWayKeepsThatClass(t *testing.T) {
	_, err := composeStopWith(t, answer(http.StatusServiceUnavailable, "daemon going away"), answer(http.StatusServiceUnavailable, "daemon going away"))
	if !errors.Is(err, plugin.ErrUnavailable) || errors.Is(err, plugin.ErrConflict) {
		t.Fatalf("err = %v, want unavailable (503), not a conflict", err)
	}

	_, mixed := composeStopWith(t, answer(http.StatusServiceUnavailable, "daemon going away"), answer(http.StatusNotFound, "No such container: db"))
	if !errors.Is(mixed, plugin.ErrConflict) {
		t.Fatalf("err = %v, want a conflict when containers failed in different ways", mixed)
	}
}

func TestComposeRunAgainstAnOfflineAgentSaysTheAgentIsOffline(t *testing.T) {
	_, s := composeDaemon(t, "")
	rc := rcFor(s, map[string]string{"project": "shop"})
	_, err := composeEach(rc, "stop", func(*Session, string) error {
		return fmt.Errorf("%w: %w", plugin.ErrAgentUnavailable, errors.New("yamux: session shutdown"))
	})
	msg, ref := plugin.PublicError(err, nil)
	if status, _ := plugin.HTTPStatusFor(err); status != http.StatusServiceUnavailable || msg != plugin.AgentOfflineMessage || ref != "" {
		t.Fatalf("status %d, client text %q (ref %q), want 503 saying the agent is offline", status, msg, ref)
	}
}

func TestComposeRunTheDaemonRefusesIsForbidden(t *testing.T) {
	_, err := composeStopWith(t, answer(http.StatusForbidden, "authorization denied by plugin opa"), answer(http.StatusForbidden, "authorization denied by plugin opa"))
	if status, _ := plugin.HTTPStatusFor(err); status != http.StatusForbidden {
		t.Fatalf("err = %v (status %d), want 403", err, status)
	}
}

func TestComposeRunCanceledMidwayDoesNotShowTheEngineSocket(t *testing.T) {
	_, s := composeDaemon(t, "")
	rc := rcFor(s, map[string]string{"project": "shop"})
	_, err := composeEach(rc, "stop", func(_ *Session, id string) error {
		return DockerErr(&url.Error{Op: "Post", URL: "http://%2Fvar%2Frun%2Fdocker.sock/v1.47/containers/" + id + "/stop", Err: context.Canceled})
	})
	msg, _ := plugin.PublicError(err, nil)
	if !errors.Is(err, context.Canceled) || strings.Contains(msg, "docker.sock") || strings.Contains(msg, "http://") {
		t.Fatalf("err = %v, client text %q, want a cancel without the socket URL", err, msg)
	}
}

func TestComposePartialFailureIsAConflictWhateverTheFirstContainerSaid(t *testing.T) {
	gone := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"No such container: web"}`))
	}
	_, s := newCountingDaemon(t, map[string]any{
		"/containers/json":          []map[string]any{composeFixture("web", "shop", "running"), composeFixture("db", "shop", "running")},
		"POST /containers/web/stop": gone,
		"POST /containers/db/stop":  func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) },
	})
	_, err := ComposeStop(rcFor(s, map[string]string{"project": "shop"}))
	if !errors.Is(err, plugin.ErrConflict) || errors.Is(err, plugin.ErrNotFound) {
		t.Fatalf("err = %v, want a conflict, not the first container's not-found", err)
	}
}

func TestComposeAuditsEveryContainerDoneOnSuccess(t *testing.T) {
	_, s := composeDaemon(t, "")
	rc := rcFor(s, map[string]string{"project": "shop"})
	if _, err := ComposeRestart(rc); err != nil {
		t.Fatal(err)
	}
	audit := rc.AuditDetails()
	if !strings.HasPrefix(audit["done"], "2: ") || !strings.Contains(audit["done"], "web") || !strings.Contains(audit["done"], "db") || audit["failed"] != "0" {
		t.Fatalf("audit = %v, want both containers done and none failed", audit)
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
