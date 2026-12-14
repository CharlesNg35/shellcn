package dockerengine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/plugins/shared/execfs"
	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/plugins/shared/termshell"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const containerFileReadLimit = filesystem.InlineEditLimit

// errNoContainerShell mirrors the Kubernetes pod file browser: a container
// without the coreutils the exec-backed browser needs (e.g. a distroless image)
// can't be browsed.
var errNoContainerShell = fmt.Errorf("%w: this container has no shell or file utilities (e.g. a distroless image), so file browsing is unavailable", plugin.ErrNotSupported)

// ContainerFilesTab builds a generic file browser over a running container,
// backed by exec. prefix is the route-ID namespace (e.g. "docker.container");
// each plugin wires the concrete route IDs so the shared handlers stay
// plugin-agnostic.
func ContainerFilesTab(prefix string) plugin.Panel {
	return plugin.Panel{
		Key: "files", Label: "Files", Icon: plugin.Lucide("folder"),
		Type:   plugin.PanelFileBrowser,
		Source: &plugin.DataSource{RouteID: prefix + ".files.list", Params: map[string]string{"id": "${resource.uid}", "path": "/"}},
		Config: plugin.FileBrowserConfig{
			PathParam: "path",
			Routes: plugin.FileBrowserRoutes{
				Read:     prefix + ".files.read",
				Download: prefix + ".files.download",
				Write:    prefix + ".files.write",
				Mkdir:    prefix + ".files.mkdir",
				Rename:   prefix + ".files.rename",
				Delete:   prefix + ".files.delete",
				Search:   prefix + ".files.search",
			},
			Upload:   plugin.FileUploadConfig{RouteID: prefix + ".files.upload", FieldName: "files", Multiple: true, MaxBytes: plugin.MaxUploadBytes},
			Writable: true,
		},
		VisibleWhen: WhenState("running"),
	}
}

// ContainerFileUploadSchema declares the multipart upload input.
func ContainerFileUploadSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Upload", Fields: []plugin.Field{
		{Key: "files", Label: "Files", Type: plugin.FieldFile, Required: true},
	}}}}
}

func containerFileTarget(rc *plugin.RequestContext) (*Session, string, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, "", err
	}
	id := strings.TrimSpace(rc.Param("id"))
	if id == "" {
		return nil, "", fmt.Errorf("%w: container id is required", plugin.ErrInvalidInput)
	}
	return s, id, nil
}

// containerFilePath canonicalizes a path to an absolute, traversal-free form.
func containerFilePath(p string) string {
	if p = strings.TrimSpace(p); p == "" || p == "." {
		return "/"
	}
	clean := path.Clean("/" + strings.TrimPrefix(p, "/"))
	if clean == "." {
		clean = "/"
	}
	return clean
}

// cleanContainerFileName rejects separators and traversal so an upload/mkdir
// name can only land directly under the chosen directory.
func cleanContainerFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("%w: invalid file name", plugin.ErrInvalidInput)
	}
	return name, nil
}

func ContainerFilesList(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := containerFilePath(rc.Param("path"))
	items, err := execfs.List(rc.Ctx, s.execFor(id), dir)
	if err != nil {
		return nil, err
	}
	return filesystem.FilePage{Items: items, Path: dir}, nil
}

func ContainerFileSearch(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	q, err := filesystem.ParseSearch(rc)
	if err != nil {
		return nil, err
	}
	return execfs.Search(rc.Ctx, s.execFor(id), containerFilePath(rc.Param("path")), q)
}

func ContainerFileRead(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := containerFilePath(rc.Param("path"))
	// One round-trip: the real byte size (stat, falling back to wc) on the first
	// line, then a preview read one byte past the cap so truncation is detectable.
	// The path is a positional arg ($1), never interpolated, so it can't inject shell.
	script := fmt.Sprintf(`s=$(stat -c %%s "$1" 2>/dev/null || wc -c < "$1" 2>/dev/null); printf '%%s\n' "$s"; head -c %d "$1"`, containerFileReadLimit+1)
	out, err := s.execCapture(rc.Ctx, id, []string{"sh", "-c", script, "sh", p}, nil)
	if err != nil {
		return nil, err
	}
	return containerFileContent(p, out), nil
}

// containerFileContent splits the size probe from the preview bytes and
// classifies the result, mirroring the shared filesystem preview contract.
func containerFileContent(p string, raw []byte) filesystem.FileContent {
	size, body := splitContainerSizeProbe(raw)
	return filesystem.PreviewContent(p, size, body)
}

func splitContainerSizeProbe(raw []byte) (int64, []byte) {
	head, body, found := bytes.Cut(raw, []byte{'\n'})
	if !found {
		return 0, raw
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(string(head)), 10, 64)
	return size, body
}

// containerFileSize reports a file's byte size, or -1 when it doesn't exist or
// can't be probed. The path is a positional arg, never interpolated.
func containerFileSize(ctx context.Context, s *Session, id, p string) int64 {
	out, err := s.execCapture(ctx, id, []string{"sh", "-c", `[ -f "$1" ] && { stat -c %s "$1" 2>/dev/null || wc -c < "$1"; }`, "sh", p}, nil)
	if err != nil {
		return -1
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return -1
	}
	return size
}

func ContainerFileDownload(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := containerFilePath(rc.Param("path"))
	body, err := s.execStream(rc.Ctx, id, []string{"cat", "--", p})
	if err != nil {
		return nil, err
	}
	return containerDownload(p, filesystem.Flag(rc.Param("inline")), body), nil
}

// containerDownload builds the streamed download response. Size is -1 because the
// byte count is unknown up front (cat streams); a zero Size would be sent as
// Content-Length: 0 and truncate the body, breaking downloads and inline
// image/pdf/audio/video previews.
func containerDownload(p string, inline bool, body io.ReadCloser) *plugin.Download {
	mimeType := filesystem.MimeFor(p)
	if mimeType == "" {
		mimeType, body = filesystem.SniffStream(body)
	}
	return &plugin.Download{Name: path.Base(p), MIME: mimeType, Size: -1, Inline: inline, Body: body}
}

func ContainerFileWrite(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := containerFilePath(rc.Param("path"))
	var req struct {
		Content string `json:"content"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if err := filesystem.CheckInlineEditable(containerFileSize(rc.Ctx, s, id, p)); err != nil {
		return nil, err
	}
	if err := execfs.Save(rc.Ctx, s.execFor(id), p, strings.NewReader(req.Content), int64(len(req.Content))); err != nil {
		return nil, err
	}
	return ActionResult{OK: true}, nil
}

func ContainerFileUpload(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := containerFilePath(rc.Param("path"))
	files := rc.Uploads("files")
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no files uploaded", plugin.ErrInvalidInput)
	}
	names := make([]string, len(files))
	for i, file := range files {
		if names[i], err = cleanContainerFileName(file.Filename); err != nil {
			return nil, err
		}
	}
	if err := execfs.CheckUpload(rc.Ctx, s.execFor(id), dir, names, filesystem.Flag(rc.Param("overwrite"))); err != nil {
		return nil, err
	}
	stored := make([]plugin.StoredFile, len(files))
	for i, file := range files {
		src, err := file.Open()
		if err != nil {
			return nil, DockerErr(err)
		}
		counted := &plugin.CountingReader{Reader: src}
		_, err = containerWriteFile(rc.Ctx, s, id, path.Join(dir, names[i]), counted, file.Size)
		_ = src.Close()
		if err != nil {
			return nil, err
		}
		stored[i] = plugin.StoredFile{Name: names[i], Size: counted.N}
	}
	return plugin.UploadResult{OK: true, Files: stored}, nil
}

func ContainerFileMkdir(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := containerFilePath(rc.Param("path"))
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanContainerFileName(req.Name)
	if err != nil {
		return nil, err
	}
	if err := execfs.Mkdir(rc.Ctx, s.execFor(id), path.Join(dir, name)); err != nil {
		return nil, err
	}
	return ActionResult{OK: true}, nil
}

func ContainerFileRename(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := containerFilePath(rc.Param("path"))
	if p == "/" {
		return nil, fmt.Errorf("%w: refusing to rename the root directory", plugin.ErrInvalidInput)
	}
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanContainerFileName(req.Name)
	if err != nil {
		return nil, err
	}
	if err := execfs.Rename(rc.Ctx, s.execFor(id), p, path.Join(path.Dir(p), name)); err != nil {
		return nil, err
	}
	return ActionResult{OK: true}, nil
}

func ContainerFileDelete(rc *plugin.RequestContext) (any, error) {
	s, id, err := containerFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p, err := execfs.DeletePath(rc.Param("path"))
	if err != nil {
		return nil, err
	}
	if err := execfs.Delete(rc.Ctx, s.execFor(id), p, filesystem.Flag(rc.Param("recursive"))); err != nil {
		return nil, err
	}
	return ActionResult{OK: true}, nil
}

func containerWriteFile(ctx context.Context, s *Session, id, p string, src io.Reader, size int64) (any, error) {
	if err := execfs.Write(ctx, s.execFor(id), p, src, size); err != nil {
		return nil, err
	}
	return ActionResult{OK: true}, nil
}

// execFor binds execCapture to one container for the shared exec file helpers.
func (s *Session) execFor(id string) execfs.Exec {
	return func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error) {
		return s.execCapture(ctx, id, argv, stdin)
	}
}

// execCapture runs a non-interactive command in a container over exec and
// returns its stdout, surfacing stderr on a non-zero exit. A missing shell or
// coreutil (distroless) is reported as errNoContainerShell. When stdin is
// non-nil it is streamed to the command; the copy runs concurrently with the
// output read so a bulk upload can't deadlock on a full pipe.
func (s *Session) execCapture(ctx context.Context, id string, command []string, stdin io.Reader) ([]byte, error) {
	resp, execID, err := s.execAttach(ctx, id, command, stdin != nil)
	if err != nil {
		return nil, err
	}
	defer resp.Close()
	if stdin != nil {
		plugin.Go("docker exec input", func() {
			_, _ = io.Copy(resp.Conn, stdin)
			_ = resp.CloseWrite()
		})
	}
	var stdout, stderr bytes.Buffer
	if _, err := stdcopy.StdCopy(&stdout, &stderr, resp.Reader); err != nil {
		return stdout.Bytes(), fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	}
	// Wait for the exec to actually finish before trusting the exit code. Over the
	// agent loopback bridge a streamed write half-closes stdin, and the bridge
	// tears down the reverse direction on that half-close, so StdCopy can return
	// before the command has finished writing. A single point-in-time inspect
	// would then race a still-running exec and report a failed write (e.g. exit
	// 1/126/127) as success; polling to completion makes the result authoritative
	// on both the direct socket and the agent bridge.
	inspect, err := s.waitExecDone(ctx, execID)
	if err == nil && inspect.ExitCode != 0 {
		if inspect.ExitCode == 126 || inspect.ExitCode == 127 {
			return stdout.Bytes(), errNoContainerShell
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", plugin.ErrUnavailable, msg)
		}
		return stdout.Bytes(), fmt.Errorf("%w: command exited with status %d", plugin.ErrUnavailable, inspect.ExitCode)
	}
	return stdout.Bytes(), nil
}

// waitExecDone polls ExecInspect until the exec is no longer running so its exit
// code is authoritative. It returns as soon as the exec is done (immediately on a
// direct socket, where StdCopy already blocked to completion) and honors context
// cancellation. An inspect error is returned to the caller, which falls back to
// treating the command as successful — matching the prior best-effort behavior.
func (s *Session) waitExecDone(ctx context.Context, execID string) (dockerclient.ExecInspectResult, error) {
	for {
		inspect, err := s.cli.ExecInspect(ctx, execID, dockerclient.ExecInspectOptions{})
		if err != nil || !inspect.Running {
			return inspect, err
		}
		select {
		case <-ctx.Done():
			return inspect, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// execStream runs a command and streams its demultiplexed stdout, for downloads.
func (s *Session) execStream(ctx context.Context, id string, command []string) (io.ReadCloser, error) {
	resp, _, err := s.execAttach(ctx, id, command, false)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	plugin.Go("docker exec stream", func() {
		defer func() { _ = pw.CloseWithError(plugin.ErrPanicked) }()
		defer resp.Close()
		_, err := stdcopy.StdCopy(pw, io.Discard, resp.Reader)
		resp.Close()
		_ = pw.CloseWithError(err)
	})
	return pr, nil
}

// execAttach creates and attaches to a non-TTY exec so stdout/stderr stay
// demultiplexable via stdcopy and stdin can carry bulk binary writes.
func (s *Session) execAttach(ctx context.Context, id string, command []string, stdin bool) (dockerclient.HijackedResponse, string, error) {
	created, err := s.cli.ExecCreate(ctx, id, dockerclient.ExecCreateOptions{
		AttachStdin:  stdin,
		AttachStdout: true,
		AttachStderr: true,
		Cmd:          command,
	})
	if err != nil {
		if termshell.MissingExecutableError(err) {
			return dockerclient.HijackedResponse{}, "", errNoContainerShell
		}
		return dockerclient.HijackedResponse{}, "", DockerErr(err)
	}
	resp, err := s.cli.ExecAttach(ctx, created.ID, dockerclient.ExecAttachOptions{})
	if err != nil {
		if termshell.MissingExecutableError(err) {
			return dockerclient.HijackedResponse{}, "", errNoContainerShell
		}
		return dockerclient.HijackedResponse{}, "", DockerErr(err)
	}
	return resp.HijackedResponse, created.ID, nil
}
