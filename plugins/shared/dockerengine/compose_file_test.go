package dockerengine

import (
	"errors"
	"fmt"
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
	root, dir, main, other, log, mountinfo string
	pin                                    rootPin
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
	r := composeScriptRun{
		root: filepath.Dir(dir), dir: dir, main: filepath.Join(dir, "compose.yaml"),
		other: filepath.Join(dir, "compose.override.yaml"), log: filepath.Join(dir, "docker.log"),
		mountinfo: filepath.Join(t.TempDir(), "mountinfo"),
	}
	r.pin = rootPin{dev: "0:42", folder: r.root}
	r.mounts(t, "0:42 "+r.root+" ro", "0:42 "+dir+" rw")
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
	script := strings.NewReplacer(composeCandidate, candidate, composeOriginal, orig, composeMountInfo, r.mountinfo).Replace(composeApplyScript)
	cmd := exec.Command("sh", "-c", script, "sh", "shop", r.root, r.pin.dev, r.pin.folder, r.dir, r.main, flag(dry), flag(force), r.other)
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

// mounts writes the helper's mount table as the kernel would list it: the
// root's mount ("dev host-path options") at composeRootMount, then the
// project directory's at r.dir.
func (r composeScriptRun) mounts(t *testing.T, root, project string) {
	t.Helper()
	line := func(id int, spec, at string) string {
		f := strings.Fields(spec)
		return fmt.Sprintf("%d 1 %s %s %s %s,relatime - ext4 /dev/sda1 rw\n", id, f[0], f[1], at, f[2])
	}
	info := "1 0 0:1 / / rw - overlay overlay rw\n" + line(2, root, composeRootMount) + line(3, project, r.dir)
	if err := os.WriteFile(r.mountinfo, []byte(info), 0o600); err != nil {
		t.Fatal(err)
	}
}

// read runs the read script for file and returns its exit code and output.
func (r composeScriptRun) read(t *testing.T, file string) (int, string) {
	t.Helper()
	script := strings.ReplaceAll(composeReadScript, composeMountInfo, r.mountinfo)
	out, err := exec.Command("sh", "-c", script, "sh", r.root, r.pin.dev, r.pin.folder, r.dir, file).CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return exit.ExitCode(), string(out)
	}
	if err != nil {
		t.Fatalf("run script: %v", err)
	}
	return 0, string(out)
}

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
	s.composeRoots = []string{"/srv"}
	s.composePins = composeRootPins("/srv 8:1 /srv")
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
		{"/srv/my shop", []string{"/srv/my shop/compose.yaml"}, false},
		{"/tmp/shop", []string{"/tmp/shop/compose.yaml"}, false},
		{"/shellcn-root/shop", []string{"/shellcn-root/shop/compose.yaml"}, false},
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
		s.composeRoots = []string{"/etc", "/root", "/var", "/home", "/proc", "/lib64", "/run", "/usr"}
		_, err := s.composeProjectFor(t.Context(), "zz")
		if err == nil {
			t.Errorf("labels working_dir=%s config_files=%s: editable, want refused", tc.wd, tc.file)
		}
	}
}

func TestComposeEditorIsOffUntilAnAdministratorSetsRoots(t *testing.T) {
	c := summaryContainer("web", "web", "running", "img", nil, nil)
	c["Labels"] = map[string]string{ComposeProjectLabel: "shop", ComposeWorkingDirLabel: "/srv/shop", ComposeConfigFilesLabel: "/srv/shop/compose.yaml"}
	_, s := newCountingDaemon(t, map[string]any{"/containers/json": []map[string]any{c}})
	_, err := s.composeProjectFor(t.Context(), "shop")
	if !errors.Is(err, plugin.ErrNotSupported) || !strings.Contains(plugin.UserMessage(err), "Compose project roots") || !strings.Contains(plugin.UserMessage(err), "administrator") {
		t.Fatalf("err = %v (%q), want it to say an administrator sets Compose project roots", err, plugin.UserMessage(err))
	}
}

func TestComposeEditorOpensOnlyProjectsInsideAConfiguredRoot(t *testing.T) {
	for _, tc := range []struct {
		wd, root string
	}{
		{"/srv/stacks/shop", "/srv/stacks"},
		{"/srv/stacks", "/srv/stacks"},
		{"/srv/stacks/team/a/shop", "/srv/stacks/team"},
		{"/srv/stacksfake/shop", ""},
		{"/srv/other/shop", ""},
		{"/opt/shop", ""},
	} {
		c := summaryContainer("x", "x", "running", "img", nil, nil)
		c["Labels"] = map[string]string{ComposeProjectLabel: "zz", ComposeWorkingDirLabel: tc.wd, ComposeConfigFilesLabel: tc.wd + "/compose.yaml"}
		_, s := newCountingDaemon(t, map[string]any{"/containers/json": []map[string]any{c}})
		s.composeRoots = []string{"/srv/stacks", "/srv/stacks/team"}
		s.composePins = composeRootPins("/srv/stacks 8:1 /srv/stacks\n/srv/stacks/team 8:1 /srv/stacks/team")
		p, err := s.composeProjectFor(t.Context(), "zz")
		if tc.root == "" {
			if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(plugin.UserMessage(err), "outside this connection's Compose project roots") {
				t.Errorf("%s: err = %v, want refused as outside the roots", tc.wd, err)
			}
			continue
		}
		if err != nil || p.root != tc.root {
			t.Errorf("%s: root %q, err %v; want root %s", tc.wd, p.root, err, tc.root)
		}
	}
}

func TestComposeRootsMustBePlainHostFolders(t *testing.T) {
	for _, raw := range []string{"srv/stacks", "/", "/srv/stacks/", "/srv/a/../b", "/etc", "/var/lib/docker/volumes", "/home/ana/.config", "/srv/my stacks", "/tmp", "/shellcn-root"} {
		fields, err := CheckComposeRoots(t.Context(), map[string]any{ComposeRootsKey: "/srv/ok\n" + raw, ComposeRootPinsKey: "/srv/ok 8:1 /srv/ok"})
		if err != nil || len(fields) != 1 || fields[0].Field != ComposeRootsKey || !strings.Contains(fields[0].Message, raw) || strings.Contains(fields[0].Message, "/srv/ok") {
			t.Errorf("%q: fields %+v, err %v; want only it refused", raw, fields, err)
		}
	}
	pins := "/srv/stacks 8:1 /srv/stacks\n/opt/compose 8:2 /opt/compose"
	if fields, err := CheckComposeRoots(t.Context(), map[string]any{ComposeRootsKey: " /srv/stacks \n\n/opt/compose\n", ComposeRootPinsKey: pins}); err != nil || len(fields) != 0 {
		t.Fatalf("plain pinned roots refused: %+v %v", fields, err)
	}
	for name, pins := range map[string]string{
		"no pins":                          "",
		"one root unpinned":                "/srv/stacks 8:1 /srv/stacks",
		"a pin at a filesystem top":        "/srv/stacks 8:1 /srv/stacks\n/opt/compose 8:2 /",
		"a malformed device":               "/srv/stacks 8:1 /srv/stacks\n/opt/compose sda /compose",
		"a relative folder":                "/srv/stacks 8:1 /srv/stacks\n/opt/compose 8:2 compose",
		"a root pinned to a link's target": "/srv/stacks 8:1 /srv/stacks\n/opt/compose 8:2 /etc",
	} {
		fields, _ := CheckComposeRoots(t.Context(), map[string]any{ComposeRootsKey: "/srv/stacks\n/opt/compose", ComposeRootPinsKey: pins})
		if len(fields) != 1 || fields[0].Field != ComposeRootPinsKey || !strings.Contains(fields[0].Message, "Pin roots") {
			t.Errorf("%s: fields %+v, want the pins refused", name, fields)
		}
	}
	if p := ComposeRootPinsField(); !p.AdminOnly || p.Probe == nil || p.Probe.Label != "Pin roots" || p.Probe.Requires[0] != ComposeRootsKey {
		t.Fatalf("pins field = %+v, want an admin-only field filled by Pin roots", p)
	}
	if got := ComposeRoots(" /srv/stacks \n\n/opt/compose\n"); strings.Join(got, ",") != "/srv/stacks,/opt/compose" {
		t.Fatalf("roots = %q", got)
	}
	f := ComposeRootsField()
	if !f.AdminOnly || f.Secret || f.Type != plugin.FieldTextarea {
		t.Fatalf("field = %+v, want an admin-only, non-secret textarea", f)
	}
}

func TestComposeHelperMountsOnlyTheRootAndTheProject(t *testing.T) {
	p := composeProject{root: "/srv/stacks", workdir: "/srv/stacks/shop"}
	read := (helperRun{}).mounts(p)
	if len(read) != 2 ||
		read[0].Source != "/srv/stacks" || read[0].Target != composeRootMount || !read[0].ReadOnly ||
		read[1].Source != "/srv/stacks/shop" || read[1].Target != "/srv/stacks/shop" || !read[1].ReadOnly {
		t.Fatalf("read mounts = %+v, want the root and the project, both read-only", read)
	}
	write := (helperRun{writable: true}).mounts(p)
	if !write[0].ReadOnly || write[1].ReadOnly {
		t.Fatalf("write mounts = %+v, want the root read-only and the project read-write", write)
	}
}

func TestComposeHelperChecksTheMountsAgainstThePinBeforeOpeningAnything(t *testing.T) {
	for name, tc := range map[string]struct {
		pin, root, project string
		ok                 bool
	}{
		"the project folder under the pinned root":           {"0:42 {root}", "0:42 {root} ro", "0:42 {dir} rw", true},
		"a host path seen through a parent mount":            {"0:7 /var/lib/x{root}", "0:7 /var/lib/x{root} ro", "0:7 /var/lib/x{dir} rw", true},
		"a root pinned at the top of its filesystem":         {"0:7 /", "0:7 / ro", "0:7 /{rel} rw", false},
		"a root since replaced by a symlink to /etc":         {"0:42 {root}", "0:42 /etc ro", "0:42 /etc/{rel} rw", false},
		"a root since replaced by another filesystem's top":  {"0:42 {root}", "0:9 / ro", "0:9 /{rel} rw", false},
		"a root whose folder only ends like the pinned one":  {"0:42 {root}", "0:42 /x{root} ro", "0:42 /x{dir} rw", false},
		"the pinned folder on another device":                {"0:42 {root}", "0:43 {root} ro", "0:43 {dir} rw", false},
		"a project folder that is a symlink out of the root": {"0:42 {root}", "0:42 {root} ro", "0:42 /etc rw", false},
		"a project folder linked to another project":         {"0:42 {root}", "0:42 {root} ro", "0:42 {root}/other rw", false},
		"a project folder on another filesystem":             {"0:42 {root}", "0:42 {root} ro", "0:43 {dir} rw", false},
		"a root mounted read-write":                          {"0:42 {root}", "0:42 {root} rw", "0:42 {dir} rw", false},
	} {
		r := newComposeScriptRun(t)
		fill := strings.NewReplacer("{root}", r.root, "{dir}", r.dir, "{rel}", filepath.Base(r.dir)).Replace
		pin := strings.Fields(fill(tc.pin))
		r.pin = rootPin{dev: pin[0], folder: pin[1]}
		r.mounts(t, fill(tc.root), fill(tc.project))
		code, out := r.read(t, r.main)
		if tc.ok != (code == 0) || (!tc.ok && (code != composeExitMount || out != "")) {
			t.Errorf("%s: read exit %d (%q), want ok %v", name, code, out, tc.ok)
		}
		if !tc.ok {
			if code, _ := r.run(t, "services: {}\n", loadedCompose, false, true); code != composeExitMount || r.calls() != "" || r.mainFile(t) != loadedCompose {
				t.Errorf("%s: apply exit %d, calls %q: want refused before any docker call or write", name, code, r.calls())
			}
		}
	}
	if err := composeApplyError(composeExitMount, "", "/srv/x/compose.yaml"); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("err = %v, want forbidden", err)
	}
}

func TestComposeReadScriptRefusesAFileThatIsNotYAML(t *testing.T) {
	r := newComposeScriptRun(t)
	env := filepath.Join(r.dir, ".env")
	if err := os.WriteFile(env, []byte("TOKEN=secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := r.read(t, env); code != composeExitOutside || strings.Contains(out, "secret") {
		t.Fatalf("read exit %d, output %q: want a non-YAML file refused", code, out)
	}
}

func TestComposeEditorRefusesAComposeFileThatLinksOutOfTheProject(t *testing.T) {
	for name, target := range map[string]func(r composeScriptRun) string{
		"a symlink outside the root":           func(composeScriptRun) string { return filepath.Join(t.TempDir(), "secret.yml") },
		"a symlink to another project":         func(r composeScriptRun) string { return filepath.Join(r.root, "other", "compose.yml") },
		"a relative symlink climbing out":      func(composeScriptRun) string { return "../other/compose.yml" },
		"a symlink into a system tree":         func(composeScriptRun) string { return "/etc/hostname" },
		"a symlink to a non-YAML project file": func(r composeScriptRun) string { return filepath.Join(r.dir, "secrets.txt") },
	} {
		r := newComposeScriptRun(t)
		dest := target(r)
		abs := dest
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(r.dir, abs)
		}
		if !strings.HasPrefix(abs, "/etc/") {
			_ = os.MkdirAll(filepath.Dir(abs), 0o755)
			if err := os.WriteFile(abs, []byte("SECRET\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := os.ReadFile(abs)
		_ = os.Remove(r.main)
		if err := os.Symlink(dest, r.main); err != nil {
			t.Fatal(err)
		}
		if code, out := r.read(t, r.main); code != composeExitOutside || strings.Contains(out, "SECRET") || out != "" {
			t.Errorf("%s: read exit %d, output %q: want refused without content", name, code, out)
		}
		if code, _ := r.run(t, "services: {}\n", string(before), false, true); code != composeExitOutside || r.calls() != "" {
			t.Errorf("%s: apply exit %d, calls %q: want refused before any check or write", name, code, r.calls())
		}
		if after, _ := os.ReadFile(abs); string(after) != string(before) {
			t.Errorf("%s: the link's target was written: %q", name, after)
		}
	}
	if err := composeApplyError(composeExitOutside, "", "/srv/x/compose.yaml"); !errors.Is(err, plugin.ErrNotSupported) {
		t.Fatalf("err = %v, want not supported", err)
	}
}

func TestComposeEditorRefusesAHardLinkedComposeFile(t *testing.T) {
	r := newComposeScriptRun(t)
	outside := filepath.Join(t.TempDir(), "secret.yml")
	if err := os.WriteFile(outside, []byte("SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(r.main)
	if err := os.Link(outside, r.main); err != nil {
		t.Skip("hard links across these folders are not possible here")
	}
	if code, out := r.read(t, r.main); code != composeExitOutside || strings.Contains(out, "SECRET") {
		t.Fatalf("read exit %d, output %q: want a hard-linked file refused", code, out)
	}
}

func TestComposeEditorReadsAFileThroughALinkInsideTheProject(t *testing.T) {
	r := newComposeScriptRun(t)
	sub := filepath.Join(r.dir, "deploy")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(r.main, filepath.Join(sub, "compose.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("deploy/compose.yaml", r.main); err != nil {
		t.Fatal(err)
	}
	if code, out := r.read(t, r.main); code != 0 || out != loadedCompose {
		t.Fatalf("read exit %d = %q, want the linked file inside the project", code, out)
	}
}

func TestComposeReadScriptReadsAFileInsideTheProject(t *testing.T) {
	r := newComposeScriptRun(t)
	if code, out := r.read(t, r.main); code != 0 || out != loadedCompose {
		t.Fatalf("read exit %d = %q; want the file", code, out)
	}
}

// TestComposeEditorWinsNoSwapRace swaps a project subfolder between a real
// folder and a symlink out of the project while the helper reads and writes
// through it: a check of the path followed by a separate open would
// sometimes follow the link, opening first and checking the open file never
// does.
func TestComposeEditorWinsNoSwapRace(t *testing.T) {
	if testing.Short() {
		t.Skip("swap race runs many shells")
	}
	r := newComposeScriptRun(t)
	outside := t.TempDir()
	secret := filepath.Join(outside, "compose.yaml")
	if err := os.WriteFile(secret, []byte("SECRET: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	realDir, link, sub := filepath.Join(r.dir, "real"), filepath.Join(r.dir, "link"), filepath.Join(r.dir, "sub")
	if err := os.Mkdir(realDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realDir, "compose.yaml"), []byte(loadedCompose), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", sub); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		tmp := filepath.Join(r.dir, "swap")
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			target := "real"
			if i%2 == 1 {
				target = outside
			}
			_ = os.Remove(tmp)
			_ = os.Symlink(target, tmp)
			_ = os.Rename(tmp, sub)
		}
	}()
	file := filepath.Join(sub, "compose.yaml")
	reads, leaks, ok := 1500, 0, 0
	for range reads {
		code, out := r.read(t, file)
		if strings.Contains(out, "SECRET") {
			leaks++
		}
		if code == 0 {
			ok++
		}
	}
	r.main = file
	writes := 300
	for range writes {
		r.run(t, "services: {}\n", "", false, true)
	}
	close(stop)
	<-done
	if b, _ := os.ReadFile(secret); leaks != 0 || string(b) != "SECRET: 1\n" {
		t.Fatalf("%d of %d reads leaked the outside file, outside file now %q", leaks, reads, b)
	}
	t.Logf("%d of %d reads went through the real folder, 0 leaked; %d writes left the outside file untouched", ok, reads, writes)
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

func TestComposeEditorRefusesAnUnpinnedRoot(t *testing.T) {
	c := summaryContainer("web", "web", "running", "img", nil, nil)
	c["Labels"] = map[string]string{ComposeProjectLabel: "shop", ComposeWorkingDirLabel: "/srv/stacks/shop", ComposeConfigFilesLabel: "/srv/stacks/shop/compose.yaml"}
	_, s := newCountingDaemon(t, map[string]any{"/containers/json": []map[string]any{c}})
	s.composeRoots = []string{"/srv/stacks"}
	for _, pins := range []string{"", "/srv/stacks 8:1 /", "/opt 8:1 /opt", "/srv/stacks 8:1 /etc"} {
		s.composePins = composeRootPins(pins)
		_, err := s.composeProjectFor(t.Context(), "shop")
		if !errors.Is(err, plugin.ErrForbidden) || !strings.Contains(plugin.UserMessage(err), "Pin roots") {
			t.Errorf("pins %q: err = %v, want refused until pinned", pins, err)
		}
	}
	if got := usableRoots("/srv/stacks\n/etc\nrel\n/\n/tmp/x"); strings.Join(got, ",") != "/srv/stacks" {
		t.Fatalf("usable roots = %q, want only the plain folder", got)
	}
}

func TestPinRootsNeedsUsableRoots(t *testing.T) {
	for _, roots := range []string{"", "/etc", "/srv/a\nrel"} {
		_, err := ProbeComposeRoots(t.Context(), plugin.ProbeRequest{Field: ComposeRootPinsKey, Config: map[string]any{ComposeRootsKey: roots}}, "/var/run/docker.sock")
		if !errors.Is(err, plugin.ErrInvalidInput) {
			t.Errorf("roots %q: err = %v, want invalid input before reaching the host", roots, err)
		}
	}
}

func TestRootPinsMatchTheRootExactlyAtPinAndSaveTime(t *testing.T) {
	for _, tc := range []struct {
		pins string
		ok   bool
	}{
		{"/srv/st 8:1 /srv/st", true},
		{"/srv/st 8:1 /etc/srv/st", false},
		{"/srv/st 8:1 /home/victim/srv/st", false},
		{"/srv/st 8:1 /var/lib/lxc/ct/rootfs/srv/st", false},
		{"/srv/st 8:1 /xsrv/st", false},
		{"/srv/st 8:1 /srv", false},
		{"/srv/st 8:1 /", false},
	} {
		pin := composeRootPins(tc.pins)["/srv/st"]
		if pin.pins("/srv/st") != tc.ok {
			t.Errorf("pin %q: pins = %v, want %v", tc.pins, !tc.ok, tc.ok)
		}
		errs, _ := CheckComposeRoots(t.Context(), map[string]any{ComposeRootsKey: "/srv/st", ComposeRootPinsKey: tc.pins})
		if (len(errs) == 0) != tc.ok {
			t.Errorf("save with pin %q: errors = %v, want accepted=%v", tc.pins, errs, tc.ok)
		}
	}
}
