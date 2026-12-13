package dockerengine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// composeScriptRun runs composeApplyScript under sh with a stub docker on
// PATH that logs its argv and fails `config` or `up` when told to.
type composeScriptRun struct {
	dir, main, other, log string
}

func newComposeScriptRun(t *testing.T) composeScriptRun {
	t.Helper()
	if _, err := exec.LookPath("cmp"); err != nil {
		t.Skip("cmp is not installed")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := `#!/bin/sh
echo "$*" >> "$STUB_LOG"
case "$*" in
  *" config -q") [ -n "$FAIL_CONFIG" ] && { echo "validating ` + composeCandidate + `: services.web additional properties 'imag' not allowed" >&2; exit 15; } ;;
  *" up -d") [ -n "$FAIL_UP" ] && { echo "pull access denied for nope" >&2; exit 1; } ;;
esac
exit 0
`
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	r := composeScriptRun{dir: dir, main: filepath.Join(dir, "compose.yaml"), other: filepath.Join(dir, "compose.override.yaml"), log: filepath.Join(dir, "docker.log")}
	if err := os.WriteFile(r.main, []byte("services:\n  web:\n    image: nginx:1\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r composeScriptRun) run(t *testing.T, edited, original string, dry, force bool, env ...string) (int, string) {
	t.Helper()
	candidate, orig := filepath.Join(r.dir, "candidate.yaml"), filepath.Join(r.dir, "original.yaml")
	_ = os.WriteFile(candidate, []byte(edited), 0o600)
	_ = os.WriteFile(orig, []byte(original), 0o600)
	script := strings.NewReplacer(composeCandidate, candidate, composeOriginal, orig, composeHostRoot, "").Replace(composeApplyScript)
	cmd := exec.Command("sh", "-c", script, "sh", "shop", r.dir, r.main, flag(dry), flag(force), r.other)
	cmd.Env = append([]string{"PATH=" + filepath.Join(r.dir, "bin") + ":/usr/bin:/bin", "STUB_LOG=" + r.log}, env...)
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatalf("run script: %v", err)
	}
	return 0, string(out)
}

// onTestHost runs a helper script against this machine's root, where the
// helper sees the Docker host's root under composeHostRoot.
func onTestHost(script string) string { return strings.ReplaceAll(script, composeHostRoot, "") }

func (r composeScriptRun) calls() string {
	b, _ := os.ReadFile(r.log)
	return string(b)
}

func (r composeScriptRun) mainFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(r.main)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

const loadedCompose = "services:\n  web:\n    image: nginx:1\n"

func TestComposeApplyValidatesWithEveryProjectFileThenWritesInPlaceAndDeploys(t *testing.T) {
	r := newComposeScriptRun(t)
	before, _ := os.Stat(r.main)
	edited := "services:\n  web:\n    image: nginx:2\n"
	if code, out := r.run(t, edited, loadedCompose, false, false); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	calls := strings.Split(strings.TrimSpace(r.calls()), "\n")
	if len(calls) != 2 ||
		!strings.HasPrefix(calls[0], "compose -p shop --project-directory "+r.dir+" -f "+filepath.Join(r.dir, "candidate.yaml")+" -f "+r.other+" config -q") ||
		calls[1] != "compose -p shop --project-directory "+r.dir+" -f "+r.main+" -f "+r.other+" up -d" {
		t.Fatalf("docker calls = %q, want config over the edit and the override, then up over the saved file", calls)
	}
	if got := r.mainFile(t); got != edited {
		t.Fatalf("compose file = %q, want the edit", got)
	}
	after, _ := os.Stat(r.main)
	if after.Mode() != before.Mode() || after.Sys().(*syscall.Stat_t).Ino != before.Sys().(*syscall.Stat_t).Ino {
		t.Fatal("the compose file was replaced, not rewritten in place: its mode or inode changed")
	}
}

func TestComposeApplyDryRunOnlyValidates(t *testing.T) {
	r := newComposeScriptRun(t)
	if code, out := r.run(t, "services:\n  web:\n    image: nginx:2\n", loadedCompose, true, false); code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	if calls := r.calls(); strings.Count(calls, "\n") != 1 || !strings.Contains(calls, "config -q") {
		t.Fatalf("docker calls = %q, want only the config check", calls)
	}
	if r.mainFile(t) != loadedCompose {
		t.Fatal("a dry run wrote the compose file")
	}
}

func TestComposeApplyRejectsAnInvalidEditWithoutWriting(t *testing.T) {
	r := newComposeScriptRun(t)
	code, out := r.run(t, "services:\n  web:\n    imag: x\n", loadedCompose, false, false, "FAIL_CONFIG=1")
	if code != composeExitInvalid || !strings.Contains(out, "additional properties 'imag' not allowed") {
		t.Fatalf("exit %d (%s), want the invalid exit with Compose's message", code, out)
	}
	if r.mainFile(t) != loadedCompose || strings.Contains(r.calls(), " up ") {
		t.Fatal("an invalid edit was written or deployed")
	}
	err := composeApplyError(code, strings.ReplaceAll(out, composeCandidate, r.main), r.main)
	if !errors.Is(err, plugin.ErrInvalidInput) || !strings.Contains(err.Error(), r.main+": services.web") {
		t.Fatalf("err = %v, want invalid input naming the real file, not the temp copy", err)
	}
}

func TestComposeApplyRefusesAFileChangedOnTheHostUnlessForced(t *testing.T) {
	r := newComposeScriptRun(t)
	edited := "services:\n  web:\n    image: nginx:2\n"
	stale := "services:\n  web:\n    image: nginx:0\n"
	code, _ := r.run(t, edited, stale, false, false)
	if code != composeExitConflict || r.calls() != "" || r.mainFile(t) != loadedCompose {
		t.Fatalf("exit %d, calls %q: want a conflict before any docker call or write", code, r.calls())
	}
	if !errors.Is(composeApplyError(code, "", r.main), plugin.ErrConflict) {
		t.Fatal("a changed file must map to a conflict")
	}
	if code, out := r.run(t, edited, stale, false, true); code != 0 || r.mainFile(t) != edited {
		t.Fatalf("forced apply exit %d (%s), want it written", code, out)
	}
}

func TestComposeApplyReportsASavedFileWhoseUpFailed(t *testing.T) {
	r := newComposeScriptRun(t)
	edited := "services:\n  web:\n    image: nope\n"
	code, out := r.run(t, edited, loadedCompose, false, false, "FAIL_UP=1")
	if code != composeExitUp || r.mainFile(t) != edited {
		t.Fatalf("exit %d, want the up failure after the file was written", code)
	}
	out, _ = cutBeforeMarker(out)
	err := composeApplyError(code, strings.TrimSpace(out), r.main)
	if !errors.Is(err, plugin.ErrUnavailable) || !strings.Contains(err.Error(), "was saved, but `docker compose up` failed: pull access denied") {
		t.Fatalf("err = %v, want it to say the file was saved and why up failed", err)
	}
}

func TestComposeProjectWithoutAFileOnTheHostIsNotEditable(t *testing.T) {
	c := summaryContainer("web", "web", "running", "img", nil, nil)
	c["Labels"] = map[string]string{ComposeProjectLabel: "bare"}
	_, s := newCountingDaemon(t, map[string]any{"/containers/json": []map[string]any{c}})
	if _, err := s.composeProjectFor(t.Context(), "bare"); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("err = %v, want not supported for a project with no compose file label", err)
	}
}

func TestComposeEditorIsDeclaredOnlyWhereTheEngineOffersIt(t *testing.T) {
	with := Engine{Prefix: "docker", Title: "Docker", ComposeEditor: true}
	routes := map[string]plugin.Route{}
	for _, r := range with.Routes() {
		routes[r.ID] = r
	}
	apply, ok := routes["docker.compose.apply"]
	if !ok || apply.Risk != plugin.RiskDestructive || !apply.Critical || apply.Method != plugin.MethodPost || apply.Timeout != composeApplyTimeout {
		t.Fatalf("apply route = %+v, want a critical destructive POST with the long timeout", apply)
	}
	if r := routes["docker.compose.file"]; r.Method != plugin.MethodGet || r.Permission != "docker.compose.write" || r.Risk != plugin.RiskPrivileged {
		t.Fatalf("file route = %+v, want a privileged compose.write GET", r)
	}
	tab := with.composeFileTab(map[string]string{"project": "${resource.uid}"})
	if len(tab) != 1 || tab[0].Type != plugin.PanelCodeEditor {
		t.Fatalf("compose file tab = %+v", tab)
	}
	cfg := tab[0].Config.(plugin.CodeEditorConfig)
	if cfg.SaveRouteID != "docker.compose.apply" || cfg.DryRunKey == "" || cfg.OriginalKey == "" || !cfg.ReviewBeforeSave || cfg.SaveLabel != "Deploy" {
		t.Fatalf("editor config = %+v, want review-first Deploy with a dry-run check and conflict guard", cfg)
	}

	without := Engine{Prefix: "podman", Title: "Podman"}
	for _, r := range without.Routes() {
		if strings.HasPrefix(r.ID, "podman.compose.file") || r.ID == "podman.compose.apply" {
			t.Fatalf("route %s declared without ComposeEditor", r.ID)
		}
	}
	if len(without.composeFileTab(nil)) != 0 {
		t.Fatal("compose file tab declared without ComposeEditor")
	}
}

func TestComposeEditorStaysInsideTheProjectDirectory(t *testing.T) {
	for _, tc := range []struct {
		wd    string
		files []string
		ok    bool
	}{
		{"/srv/shop", []string{"/srv/shop/compose.yaml", "/srv/shop/override.yml"}, true},
		{"/home/ana/apps/shop", []string{"/home/ana/apps/shop/docker-compose.yml"}, true},
		{"/", []string{"/etc/shadow"}, false},
		{"/srv/shop", []string{"/etc/shadow"}, false},
		{"/srv/shop", []string{"/srv/shop/../../etc/shadow"}, false},
		{"/srv/shop", []string{"/srv/shopping/compose.yaml"}, false},
		{"srv/shop", []string{"srv/shop/compose.yaml"}, false},
		{"/srv/shop/", []string{"/srv/shop/compose.yaml"}, false},
		{"/srv/shop", []string{"/srv/shop/.env"}, false},
		{"/srv/shop", []string{"/srv/shop/compose.yaml", "/srv/shop/secrets.txt"}, false},
	} {
		if err := composePathsConfined(composeProject{workdir: tc.wd, files: tc.files}); (err == nil) != tc.ok {
			t.Errorf("confined(%q, %q) = %v, want ok %v", tc.wd, tc.files, err, tc.ok)
		}
	}
}

func TestComposeEditorRefusesProjectsInHostSystemDirectories(t *testing.T) {
	for _, tc := range []struct{ wd, file string }{
		{"/etc", "/etc/zz-secret"},
		{"/etc", "/etc/secret.yml"},
		{"/etc/netplan", "/etc/netplan/50-cloud-init.yaml"},
		{"/root/.ssh", "/root/.ssh/id_ed25519.yml"},
		{"/root", "/root/compose.yaml"},
		{"/var/lib/docker", "/var/lib/docker/volumes/x/compose.yml"},
		{"/var/lib/docker/volumes/db/_data", "/var/lib/docker/volumes/db/_data/compose.yml"},
		{"/home/ana/.ssh", "/home/ana/.ssh/config.yml"},
		{"/home/ana/.config/app", "/home/ana/.config/app/compose.yml"},
		{"/proc/1/root", "/proc/1/root/compose.yml"},
		{"/lib64", "/lib64/compose.yml"},
		{"/run/secrets", "/run/secrets/compose.yml"},
		{"/var/run", "/var/run/compose.yml"},
		{"/usr/local/app", "/usr/local/app/compose.yml"},
	} {
		c := summaryContainer("x", "x", "running", "img", nil, nil)
		c["Labels"] = map[string]string{ComposeProjectLabel: "zz", ComposeWorkingDirLabel: tc.wd, ComposeConfigFilesLabel: tc.file}
		_, s := newCountingDaemon(t, map[string]any{"/containers/json": []map[string]any{c}})
		_, err := s.composeProjectFor(t.Context(), "zz")
		if err == nil {
			t.Errorf("labels working_dir=%s config_files=%s: editable, want refused", tc.wd, tc.file)
		}
	}
}

func TestComposeEditorRefusesAProjectDirectoryThatSymlinksIntoTheSystem(t *testing.T) {
	r := newComposeScriptRun(t)
	link := filepath.Join(r.dir, "etc-link")
	if err := os.Symlink("/etc", link); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", link, filepath.Join(link, "passwd")).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != composeExitSystem || strings.Contains(string(out), "root:") {
		t.Fatalf("read exit %v, output %q: want it refused as a system directory", err, out)
	}
	if err := composeApplyError(composeExitSystem, "", "/srv/x/compose.yaml"); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestComposeReadScriptRefusesAFileThatIsNotYAML(t *testing.T) {
	r := newComposeScriptRun(t)
	env := filepath.Join(r.dir, ".env")
	if err := os.WriteFile(env, []byte("TOKEN=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", r.dir, env).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != composeExitOutside || strings.Contains(string(out), "secret") {
		t.Fatalf("read exit %v, output %q: want a non-YAML file refused", err, out)
	}
}

func TestComposeHelperMountsTheProjectReadOnlyUnlessItWrites(t *testing.T) {
	if m := (helperRun{}).projectMount("/srv/shop"); !m.ReadOnly || m.Source != "/srv/shop" || m.Target != "/srv/shop" {
		t.Fatalf("read mount = %+v, want the project directory read-only", m)
	}
	if m := (helperRun{writable: true}).projectMount("/srv/shop"); m.ReadOnly {
		t.Fatalf("write mount = %+v, want read-write", m)
	}
}

func TestComposeEditorRefusesAComposeFileThatSymlinksOutOfTheProject(t *testing.T) {
	r := newComposeScriptRun(t)
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("root:x:0:0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(r.main); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, r.main); err != nil {
		t.Fatal(err)
	}

	read := exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", r.dir, r.main)
	out, err := read.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != composeExitOutside || strings.Contains(string(out), "root:x") {
		t.Fatalf("read exit %v, output %q: want it refused without the outside file's content", err, out)
	}

	code, _ := r.run(t, "services: {}\n", "root:x:0:0\n", false, true)
	if code != composeExitOutside || r.calls() != "" {
		t.Fatalf("apply exit %d, docker calls %q: want it refused before any check or write", code, r.calls())
	}
	if b, _ := os.ReadFile(outside); string(b) != "root:x:0:0\n" {
		t.Fatalf("the outside file was written: %q", b)
	}
	if err := composeApplyError(code, "", r.main); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("err = %v, want not supported", err)
	}
}

func TestComposeReadScriptReadsAFileInsideTheProject(t *testing.T) {
	r := newComposeScriptRun(t)
	out, err := exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", r.dir, r.main).Output()
	if err != nil || string(out) != loadedCompose {
		t.Fatalf("read = %q, %v; want the file", out, err)
	}
}

func TestComposeApplyReportsTheReplacedFilesHash(t *testing.T) {
	r := newComposeScriptRun(t)
	code, out := r.run(t, "services:\n  web:\n    image: nginx:2\n", loadedCompose, false, false)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	rest, sha := cutBeforeMarker(out)
	if sha != sha256Hex(loadedCompose) || strings.Contains(rest, composeBeforeMarker) {
		t.Fatalf("before sha = %q (output %q), want the loaded file's hash, cut from the output", sha, rest)
	}
}

func TestComposeEditAuditCountsLinesWithoutContent(t *testing.T) {
	added, removed := lineChanges("a\nb\nc\n", "a\nB\nc\nd\n")
	if added != 2 || removed != 1 {
		t.Fatalf("added %d removed %d, want 2 and 1", added, removed)
	}
	if lineCount("a\nb\n") != 2 || lineCount("a") != 1 || lineCount("") != 0 {
		t.Fatal("line count is off")
	}
}

func TestComposeReviewListsComposeWarnings(t *testing.T) {
	stderr := `time="2026-12-13T18:43:34Z" level=warning msg="The \"TAG\" variable is not set. Defaulting to a blank string."
time="2026-12-13T18:43:34Z" level=warning msg="` + composeCandidate + `: the attribute ` + "`version`" + ` is obsolete"
`
	got := composeWarnings(stderr)
	if len(got) != 2 || got[0] != `The "TAG" variable is not set. Defaulting to a blank string.` || strings.Contains(got[1], composeCandidate) {
		t.Fatalf("warnings = %q", got)
	}
	if w := composeWarnings(""); w == nil || len(w) != 0 {
		t.Fatalf("no warnings = %#v, want an empty list", w)
	}
}

func TestComposeEditorRefusesRemoteIncludeAndExtendsSources(t *testing.T) {
	for _, src := range []string{
		"include:\n  - git@127.0.0.1:x/y.git\n",
		"include:\n  - oci://127.0.0.1:5999/compose:latest\n",
		"include:\n  - path: https://github.com/x/y.git#main:compose.yaml\n",
		"include:\n  - path:\n      - ./local.yaml\n      - ${REMOTE}\n",
		"services:\n  web:\n    extends:\n      file: github.com/x/y/compose.yaml\n      service: web\n",
	} {
		if err := refuseRemoteSources(src); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("%q: err = %v, want refused", src, err)
		}
	}
	local := "include:\n  - ./db/compose.yaml\n  - path: ../shared/compose.yaml\nservices:\n  web:\n    image: nginx\n    extends:\n      file: base.yaml\n      service: web\n"
	if err := refuseRemoteSources(local); err != nil {
		t.Fatalf("local sources refused: %v", err)
	}
}

func TestComposeEditorFollowsSymlinksOnTheHostNotInTheHelper(t *testing.T) {
	r := newComposeScriptRun(t)
	data := t.TempDir()
	if err := os.WriteFile(filepath.Join(data, "compose.yaml"), []byte(loadedCompose), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(r.dir, "stack")
	if err := os.Symlink(data, link); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", link, filepath.Join(link, "compose.yaml")).Output()
	if err != nil || string(out) != loadedCompose {
		t.Fatalf("read through a project directory symlinked to an ordinary one = %q, %v; want the file", out, err)
	}
	nested := filepath.Join(data, "deep")
	if err := os.Symlink("../../../../../../../../etc", nested); err != nil {
		t.Fatal(err)
	}
	out, err = exec.Command("sh", "-c", onTestHost(composeReadScript), "sh", nested, filepath.Join(nested, "hostname.yml")).CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != composeExitSystem {
		t.Fatalf("read exit %v, output %q: want a relative symlink into /etc refused", err, out)
	}
}
