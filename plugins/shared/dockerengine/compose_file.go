package dockerengine

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"path"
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
)

// Exit codes of the helper scripts.
const (
	composeExitOutside  = 7
	composeExitConflict = 6
	composeExitInvalid  = 3
	composeExitWrite    = 4
	composeExitUp       = 5
)

// composeConfine resolves the edited file and the project directory on the
// host and stops unless the file really lies inside the directory, so a
// symlink cannot point an edit or a read elsewhere.
const composeConfine = `f=$(realpath "$main") && root=$(realpath "$wd") || exit 7
case "$f" in "$root"/*) ;; *) exit 7 ;; esac
`

// composeReadScript takes the project dir and the file to read.
const composeReadScript = `wd=$1 main=$2
` + composeConfine + `cat "$f"`

// composeApplyScript takes: project, project dir, edited file, dry ("1"),
// force ("1"), then the project's other Compose files. The edit is validated
// with every file of the project, written in place (so the file keeps its
// owner and mode) and deployed.
const composeApplyScript = `p=$1 wd=$2 main=$3 dry=$4 force=$5; shift 5
for f do set -- "$@" -f "$f"; shift; done
` + composeConfine + `if [ "$force" != 1 ] && ! cmp -s ` + composeOriginal + ` "$f"; then exit 6; fi
docker compose -p "$p" --project-directory "$wd" -f ` + composeCandidate + ` "$@" config -q || exit 3
[ "$dry" = 1 ] && exit 0
cat ` + composeCandidate + ` > "$f" || exit 4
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
	if !composePathsConfined(p) {
		return composeProject{}, fmt.Errorf("%w: project %q names Compose files outside its working directory", plugin.ErrNotSupported, p.name)
	}
	return p, nil
}

// composePathsConfined keeps the editor to the project's own directory: the
// paths come from container labels, which anyone who can start a container
// sets, so a crafted label must not open an arbitrary host file.
func composePathsConfined(p composeProject) bool {
	wd := path.Clean(p.workdir)
	if !path.IsAbs(wd) || wd == "/" || wd != p.workdir {
		return false
	}
	for _, f := range p.files {
		if !path.IsAbs(f) || path.Clean(f) != f || !strings.HasPrefix(f, wd+"/") {
			return false
		}
	}
	return true
}

type helperRun struct {
	script string
	args   []string
	socket bool
	files  map[string][]byte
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
			Binds:  binds,
			Mounts: []mount.Mount{{Type: mount.TypeBind, Source: p.workdir, Target: p.workdir}},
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
	res, err := s.runComposeHelper(rc.Ctx, p, helperRun{script: composeReadScript, args: []string{p.workdir, p.files[0]}})
	if err != nil {
		return nil, err
	}
	if res.code == composeExitOutside {
		return nil, composeApplyError(res.code, "", p.files[0])
	}
	if res.code != 0 {
		return nil, fmt.Errorf("%w: could not read %s: %s", plugin.ErrUnavailable, p.files[0], strings.TrimSpace(res.stderr))
	}
	if len(res.stdout) > MaxComposeFileBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", plugin.ErrTooLarge, p.files[0], MaxComposeFileBytes)
	}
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
	args := append([]string{p.name, p.workdir, p.files[0], flag(req.DryRun), flag(req.Force)}, p.files[1:]...)
	res, err := s.runComposeHelper(rc.Ctx, p, helperRun{
		script: composeApplyScript,
		args:   args,
		socket: true,
		files:  map[string][]byte{composeCandidate: []byte(req.Content), composeOriginal: []byte(req.Original)},
	})
	if err != nil {
		return nil, err
	}
	out := strings.TrimSpace(strings.ReplaceAll(res.stderr+res.stdout, composeCandidate, p.files[0]))
	if err := composeApplyError(res.code, out, p.files[0]); err != nil {
		return nil, err
	}
	if req.DryRun {
		return map[string]any{"ok": true, "valid": true}, nil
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
		return fmt.Errorf("%w: %s is missing or resolves outside the project directory", plugin.ErrNotSupported, file)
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
