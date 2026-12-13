package webproxy

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// swHarness runs the injected shim against a stub browser and reports which
// service workers were registered and whether the page reloaded.
const swHarness = `
const scenario = process.argv[1];
let src = "";
process.stdin.on("data", (d) => (src += d));
process.stdin.on("end", async () => {
  const registered = [];
  let reloaded = false;
  const loadListeners = [];
  const existing = scenario === "existing-app-worker"
    ? { active: { scriptURL: "https://proxy.test/p/app-sw.js" } }
    : undefined;
  const sw = {
    controller: null,
    ready: Promise.resolve({}),
    register(url) { registered.push(String(url)); return Promise.resolve({}); },
    getRegistration() { return Promise.resolve(existing); },
  };
  const noop = function () {};
  const g = {
    navigator: { serviceWorker: sw },
    location: { origin: "https://proxy.test", protocol: "https:", host: "proxy.test",
      assign: noop, replace: noop, reload() { reloaded = true; } },
    history: { pushState: noop, replaceState: noop },
    document: { readyState: "interactive", addEventListener: noop },
    sessionStorage: { getItem: () => null, setItem: noop },
    XMLHttpRequest: function () {},
    Element: function () {},
    Location: function () {},
    HTMLScriptElement: function () {}, HTMLLinkElement: function () {},
    HTMLImageElement: function () {}, HTMLAnchorElement: function () {},
  };
  g.XMLHttpRequest.prototype.open = noop;
  g.Element.prototype.setAttribute = noop;
  g.window = { fetch: noop, open: noop, addEventListener(t, f) { if (t === "load") loadListeners.push(f); } };
  g.window.WebSocket = g.window.EventSource = g.window.Worker = undefined;
  // Timers run 100x faster, so the shim's load bound passes within the run.
  g.setTimeout = (f, ms) => setTimeout(f, (ms || 0) / 100);
  const tick = () => new Promise((r) => setTimeout(r, 5));
  const run = new Function(...Object.keys(g), src);
  run(...Object.values(g));
  // The app's module script runs after the shim's own async work has settled.
  await tick();
  if (scenario === "app-registers") g.navigator.serviceWorker.register("/sw.js");
  await tick();
  if (scenario !== "load-never-fires") {
    g.document.readyState = "complete";
    loadListeners.forEach((f) => f());
  }
  if (scenario === "app-registers-on-load") g.navigator.serviceWorker.register("/sw.js");
  await new Promise((r) => setTimeout(r, 200));
  console.log(JSON.stringify({ registered, reloaded }));
});
`

func runShimScenario(t *testing.T, scenario string) (registered []string, reloaded bool) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	html := injectShim("<html><head></head><body></body></html>", "/p")
	start := strings.Index(html, "<script>") + len("<script>")
	end := strings.Index(html, "</script>")
	cmd := exec.Command(node, "-e", swHarness, scenario)
	cmd.Stdin = strings.NewReader(html[start:end])
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s", scenario, err, stderr.String())
	}
	var res struct {
		Registered []string `json:"registered"`
		Reloaded   bool     `json:"reloaded"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		t.Fatalf("%s: %v: %s", scenario, err, out)
	}
	return res.Registered, res.Reloaded
}

func TestShimLeavesTheScopeToTheAppsOwnServiceWorker(t *testing.T) {
	gateway := "/p/" + SWFile
	cases := []struct {
		scenario string
		want     []string
		reload   bool
	}{
		{"no-app-worker", []string{gateway}, true},
		{"app-registers", []string{"/p/sw.js"}, false},
		{"app-registers-on-load", []string{"/p/sw.js"}, false},
		{"existing-app-worker", nil, false},
		{"load-never-fires", []string{gateway}, true},
	}
	for _, tc := range cases {
		t.Run(tc.scenario, func(t *testing.T) {
			got, reloaded := runShimScenario(t, tc.scenario)
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("registered %q, want %q", got, tc.want)
			}
			if reloaded != tc.reload {
				t.Fatalf("reloaded = %v, want %v", reloaded, tc.reload)
			}
		})
	}
}
