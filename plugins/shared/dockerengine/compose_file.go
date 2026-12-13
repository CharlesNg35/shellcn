package dockerengine

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// A Compose project's file lives on the Docker host, where the daemon has no
// API to read or write it. Both go through a short-lived helper container
// that bind-mounts the project directory at its own path and runs the Compose
// CLI against the engine socket, so relative paths, env files and the
// project name resolve exactly as they did for the original `docker compose
// up`.

// MaxComposeFileBytes caps an edited Compose file.
const MaxComposeFileBytes = 1 << 20

// composeApplyTimeout leaves room for `up` to pull new images.
const composeApplyTimeout = 10 * time.Minute

const (
	composeHelperImage = engineShellImage
	composeCandidate   = "/tmp/shellcn-compose.yaml"
	composeOriginal    = "/tmp/shellcn-compose.orig"
	composeOutputMax   = 64 << 10
	// composeBeforeMarker prefixes the line where the apply script reports the
	// replaced file's sha256.
	composeBeforeMarker = "shellcn-before-sha256:"
)

// Exit codes of the helper scripts.
const (
	composeExitSystem   = 8
	composeExitOutside  = 7
	composeExitConflict = 6
	composeExitInvalid  = 3
	composeExitWrite    = 4
	composeExitUp       = 5
)

// hostSystemTrees are host directories a Compose project never lives in. The
// project's paths come from container labels, which any image can set, so a
// label pointing the editor at one of these is refused.
var hostSystemTrees = []string{
	"/etc", "/root", "/proc", "/sys", "/dev", "/boot", "/usr", "/bin", "/sbin",
	"/var/lib/docker", "/var/run", "/run",
}

// composeHostRoot is where the helper sees the host's root, read-only. Paths
// are resolved there, not through the project mount: Docker resolves a
// symlinked mount source on the host, so inside the container a project
// directory that links to /etc looks like a plain directory.
const composeHostRoot = "/shellcn-host"

// composeConfine resolves the project directory and the edited file on the
// host, following each symlink by hand under composeHostRoot, and stops unless
// the file is a YAML file inside the directory and neither lies in a system
// tree: the same rules as composePathsConfined, after symlinks. It leaves the
// file to read in $f (the host view) and the path to write it in $w (through
// the project mount).
var composeConfine = `set -f
resolve() {
  r= rest=$1 n=0
  while [ -n "$rest" ]; do
    c=${rest%%/*}; if [ "$c" = "$rest" ]; then rest=; else rest=${rest#*/}; fi
    case $c in ''|.) continue ;; ..) r=${r%/*}; continue ;; esac
    if [ -L "` + composeHostRoot + `$r/$c" ]; then
      n=$((n+1)); [ $n -gt 40 ] && return 1
      t=$(readlink "` + composeHostRoot + `$r/$c") || return 1
      case $t in /*) r= ;; esac
      rest=$t/$rest
    else
      r=$r/$c
    fi
  done
  echo "${r:-/}"
}
root=$(resolve "$wd") && hf=$(resolve "$main") || exit 7
case "$hf" in "$root"/*) ;; *) exit 7 ;; esac
for x in "$root" "$hf"; do case "$x" in ` + systemTreePatterns() + `) exit 8 ;; esac; done
case "$hf" in *.yml|*.yaml) ;; *) exit 7 ;; esac
f=` + composeHostRoot + `$hf w=$wd${hf#"$root"}
[ -f "$f" ] || exit 7
`

func systemTreePatterns() string {
	var pats []string
	for _, t := range hostSystemTrees {
		pats = append(pats, t, t+"/*")
	}
	return strings.Join(append(pats, "/lib*", "/home/*/.*"), "|")
}

// inSystemTree reports whether an absolute clean path is, or is under, a host
// system tree: those listed, any /lib* directory, or a dot entry in a home
// directory (~/.ssh, ~/.config).
func inSystemTree(p string) bool {
	for _, t := range hostSystemTrees {
		if p == t || strings.HasPrefix(p, t+"/") {
			return true
		}
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	if strings.HasPrefix(first, "lib") {
		return true
	}
	if rest, ok := strings.CutPrefix(p, "/home/"); ok {
		_, inside, _ := strings.Cut(rest, "/")
		return strings.Contains("/"+inside, "/.")
	}
	return false
}

func isYAMLName(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".yml" || ext == ".yaml"
}

// composeReadScript takes the project dir and the file to read.
var composeReadScript = `wd=$1 main=$2
` + composeConfine + `cat "$f"`

// composeApplyScript takes: project, project dir, edited file, dry ("1"),
// force ("1"), then the project's other Compose files. The edit is validated
// with every file of the project, written in place (so the file keeps its
// owner and mode) and deployed.
var composeApplyScript = `p=$1 wd=$2 main=$3 dry=$4 force=$5; shift 5
for f do set -- "$@" -f "$f"; shift; done
` + composeConfine + `if [ "$force" != 1 ] && ! cmp -s ` + composeOriginal + ` "$f"; then exit 6; fi
docker compose -p "$p" --project-directory "$wd" -f ` + composeCandidate + ` "$@" config -q || exit 3
[ "$dry" = 1 ] && exit 0
echo "` + composeBeforeMarker + `$(sha256sum < "$f" | cut -d' ' -f1)"
cat ` + composeCandidate + ` > "$w" || exit 4
docker compose -p "$p" --project-directory "$wd" -f "$main" "$@" up -d || exit 5`

// composeProject is where a project was started from on the Docker host.
type composeProject struct {
	name    string
	workdir string
	files   []string
}

func (s *Session) composeProjectFor(ctx context.Context, project string) (composeProject, error) {
	row, err := composeRowForProject(ctx, s, strings.TrimSpace(project))
	if err != nil {
		return composeProject{}, err
	}
	p := composeProject{name: row["name"].(string), workdir: row["workingDir"].(string)}
	for _, f := range strings.Split(row["config"].(string), ",") {
		if f = strings.TrimSpace(f); f != "" {
			p.files = append(p.files, f)
		}
	}
	if p.workdir == "" || len(p.files) == 0 {
		return composeProject{}, fmt.Errorf("%w: project %q was not started from a Compose file on this host", plugin.ErrNotSupported, p.name)
	}
	if err := composePathsConfined(p); err != nil {
		return composeProject{}, err
	}
	return p, nil
}

// composePathsConfined keeps the editor to YAML files in the project's own
// directory, outside the host's system trees: the paths come from container
// labels, which any image or anyone who can start a container sets, so a
// crafted label must not open an arbitrary host file.
func composePathsConfined(p composeProject) error {
	wd := path.Clean(p.workdir)
	if !path.IsAbs(wd) || wd == "/" || wd != p.workdir {
		return fmt.Errorf("%w: project %q has no usable working directory", plugin.ErrNotSupported, p.name)
	}
	if inSystemTree(wd) {
		return fmt.Errorf("%w: project %q claims a system directory (%s) as its working directory", plugin.ErrForbidden, p.name, wd)
	}
	for _, f := range p.files {
		if !path.IsAbs(f) || path.Clean(f) != f || !strings.HasPrefix(f, wd+"/") {
			return fmt.Errorf("%w: project %q names Compose files outside its working directory", plugin.ErrNotSupported, p.name)
		}
		if !isYAMLName(f) {
			return fmt.Errorf("%w: project %q names %s, which is not a YAML Compose file", plugin.ErrNotSupported, p.name, path.Base(f))
		}
		if inSystemTree(f) {
			return fmt.Errorf("%w: project %q names a file in a system directory", plugin.ErrForbidden, p.name)
		}
	}
	return nil
}

type helperRun struct {
	script string
	args   []string
	socket bool
	// writable mounts the project directory read-write; reads get it read-only.
	writable bool
	files    map[string][]byte
}

func (run helperRun) projectMount(dir string) mount.Mount {
	return mount.Mount{Type: mount.TypeBind, Source: dir, Target: dir, ReadOnly: !run.writable}
}

// helperResult is how a helper run ended: its exit code, its stdout and its
// stderr (where the Compose CLI reports progress and errors).
type helperResult struct {
	code           int
	stdout, stderr string
}

// runComposeHelper runs script in a throwaway Compose CLI container with the
// project directory mounted.
func (s *Session) runComposeHelper(ctx context.Context, p composeProject, run helperRun) (helperResult, error) {
	if err := s.ensureHelperImage(ctx, composeHelperImage); err != nil {
		return helperResult{}, err
	}
	env, binds := []string(nil), []string(nil)
	if run.socket {
		env, binds = engineSocketAccess(s.endpoint)
	}
	created, err := s.cli.ContainerCreate(ctx, dockerclient.ContainerCreateOptions{
		Config: &container.Config{
			Image:        composeHelperImage,
			Entrypoint:   []string{"/bin/sh", "-c", run.script, "sh"},
			Cmd:          run.args,
			Env:          env,
			WorkingDir:   p.workdir,
			Labels:       map[string]string{"app.kubernetes.io/managed-by": "shellcn"},
			AttachStdout: true,
			AttachStderr: true,
		},
		HostConfig: &container.HostConfig{
			Binds: binds,
			Mounts: []mount.Mount{
				run.projectMount(p.workdir),
				{Type: mount.TypeBind, Source: "/", Target: composeHostRoot, ReadOnly: true},
			},
		},
	})
	if err != nil {
		if cerrdefs.IsInvalidArgument(err) || strings.Contains(err.Error(), "bind source path does not exist") {
			return helperResult{}, fmt.Errorf("%w: the project directory %s is not on the Docker host; it was started from another machine", plugin.ErrNotSupported, p.workdir)
		}
		return helperResult{}, DockerErr(err)
	}
	// The helper is removed on every path, even when the request is cancelled.
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_, _ = s.cli.ContainerRemove(cleanup, created.ID, dockerclient.ContainerRemoveOptions{Force: true})
	}()
	if len(run.files) > 0 {
		archive, err := tarFiles(run.files)
		if err != nil {
			return helperResult{}, err
		}
		if _, err := s.cli.CopyToContainer(ctx, created.ID, dockerclient.CopyToContainerOptions{DestinationPath: "/", Content: archive}); err != nil {
			return helperResult{}, DockerErr(err)
		}
	}
	attach, err := s.cli.ContainerAttach(ctx, created.ID, dockerclient.ContainerAttachOptions{Stream: true, Stdout: true, Stderr: true})
	if err != nil {
		return helperResult{}, DockerErr(err)
	}
	defer attach.Close()
	wait := s.cli.ContainerWait(ctx, created.ID, dockerclient.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	if _, err := s.cli.ContainerStart(ctx, created.ID, dockerclient.ContainerStartOptions{}); err != nil {
		return helperResult{}, DockerErr(err)
	}
	stdout := &tailBuffer{max: MaxComposeFileBytes + 1}
	stderr := &tailBuffer{max: composeOutputMax}
	if _, err := stdcopy.StdCopy(stdout, stderr, attach.Reader); err != nil && ctx.Err() == nil {
		return helperResult{}, DockerErr(err)
	}
	res := helperResult{stdout: stdout.String(), stderr: stderr.String()}
	select {
	case status := <-wait.Result:
		if status.Error != nil && status.Error.Message != "" {
			return res, fmt.Errorf("%w: %s", plugin.ErrUnavailable, status.Error.Message)
		}
		res.code = int(status.StatusCode)
		return res, nil
	case err := <-wait.Error:
		return res, DockerErr(err)
	case <-ctx.Done():
		return res, ctx.Err()
	}
}

func tarFiles(files map[string][]byte) (*bytes.Buffer, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for name, data := range files {
		if err := tw.WriteHeader(&tar.Header{Name: strings.TrimPrefix(name, "/"), Mode: 0o600, Size: int64(len(data))}); err != nil {
			return nil, err
		}
		if _, err := tw.Write(data); err != nil {
			return nil, err
		}
	}
	return &buf, tw.Close()
}

// tailBuffer keeps the last max bytes written, so a long `up` keeps the
// lines that explain how it ended.
type tailBuffer struct {
	buf bytes.Buffer
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf.Write(p)
	if over := t.buf.Len() - t.max; over > 0 {
		t.buf.Next(over)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string { return strings.ToValidUTF8(t.buf.String(), "") }

// ComposeFile reads the project's main Compose file from the Docker host, as
// the editor's document text.
func ComposeFile(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	p, err := s.composeProjectFor(rc.Ctx, rc.Param("project"))
	if err != nil {
		return nil, err
	}
	rc.AuditDetail("file", p.files[0])
	res, err := s.runComposeHelper(rc.Ctx, p, helperRun{script: composeReadScript, args: []string{p.workdir, p.files[0]}})
	if err != nil {
		return nil, err
	}
	if res.code == composeExitOutside || res.code == composeExitSystem {
		return nil, composeApplyError(res.code, "", p.files[0])
	}
	if res.code != 0 {
		return nil, fmt.Errorf("%w: could not read %s: %s", plugin.ErrUnavailable, p.files[0], strings.TrimSpace(res.stderr))
	}
	if len(res.stdout) > MaxComposeFileBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", plugin.ErrTooLarge, p.files[0], MaxComposeFileBytes)
	}
	rc.AuditDetail("sha256", sha256Hex(res.stdout))
	rc.AuditDetail("lines", strconv.Itoa(lineCount(res.stdout)))
	return res.stdout, nil
}

type composeApplyRequest struct {
	Content  string `json:"content"`
	Original string `json:"original"`
	DryRun   bool   `json:"dryRun"`
	Force    bool   `json:"force"`
}

// ComposeApply validates an edited Compose file with `docker compose config`
// against the project's other files, then (unless dryRun) writes it and runs
// `docker compose up -d`. It refuses with a conflict when the file changed on
// the host since the editor loaded it, unless force is set.
func ComposeApply(rc *plugin.RequestContext) (any, error) {
	var req composeApplyRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if len(req.Content) > MaxComposeFileBytes || !utf8.ValidString(req.Content) {
		return nil, fmt.Errorf("%w: a Compose file must be UTF-8 text of at most %d bytes", plugin.ErrInvalidInput, MaxComposeFileBytes)
	}
	if strings.TrimSpace(req.Content) == "" {
		return nil, fmt.Errorf("%w: the Compose file is empty", plugin.ErrInvalidInput)
	}
	if err := refuseRemoteSources(req.Content); err != nil {
		return nil, err
	}
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	p, err := s.composeProjectFor(rc.Ctx, rc.Param("project"))
	if err != nil {
		return nil, err
	}
	rc.AuditDetail("file", p.files[0])
	rc.AuditDetail("dryRun", fmt.Sprint(req.DryRun))
	added, removed := lineChanges(req.Original, req.Content)
	rc.AuditDetail("after_sha256", sha256Hex(req.Content))
	rc.AuditDetail("lines_added", strconv.Itoa(added))
	rc.AuditDetail("lines_removed", strconv.Itoa(removed))
	args := append([]string{p.name, p.workdir, p.files[0], flag(req.DryRun), flag(req.Force)}, p.files[1:]...)
	res, err := s.runComposeHelper(rc.Ctx, p, helperRun{
		script:   composeApplyScript,
		args:     args,
		socket:   true,
		writable: !req.DryRun,
		files:    map[string][]byte{composeCandidate: []byte(req.Content), composeOriginal: []byte(req.Original)},
	})
	if err != nil {
		return nil, err
	}
	stdout, before := cutBeforeMarker(res.stdout)
	if before != "" {
		rc.AuditDetail("before_sha256", before)
	}
	out := strings.TrimSpace(strings.ReplaceAll(res.stderr+stdout, composeCandidate, p.files[0]))
	if err := composeApplyError(res.code, out, p.files[0]); err != nil {
		return nil, err
	}
	if req.DryRun {
		return map[string]any{"ok": true, "valid": true, "warnings": composeWarnings(res.stderr)}, nil
	}
	return map[string]any{"ok": true, "content": req.Content, "output": out}, nil
}

// composeApplyError maps composeApplyScript's exit code to what the user can
// act on, with the Compose CLI's own message.
func composeApplyError(code int, out, file string) error {
	switch code {
	case 0:
		return nil
	case composeExitOutside:
		return fmt.Errorf("%w: %s is missing, is not a YAML file, or resolves outside the project directory", plugin.ErrNotSupported, file)
	case composeExitSystem:
		return fmt.Errorf("%w: %s resolves into a system directory of the host", plugin.ErrForbidden, file)
	case composeExitConflict:
		return fmt.Errorf("%w: %s changed on the host since it was loaded", plugin.ErrConflict, file)
	case composeExitInvalid:
		return fmt.Errorf("%w: %s", plugin.ErrInvalidInput, out)
	case composeExitWrite:
		return fmt.Errorf("%w: could not write %s: %s", plugin.ErrUnavailable, file, out)
	case composeExitUp:
		return fmt.Errorf("%w: %s was saved, but `docker compose up` failed: %s", plugin.ErrUnavailable, file, out)
	}
	return fmt.Errorf("%w: the Compose helper exited with status %d: %s", plugin.ErrUnavailable, code, out)
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
