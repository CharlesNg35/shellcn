package kubernetes

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/remotecommand"

	"github.com/charlesng35/shellcn/plugins/shared/execfs"
	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const podFileReadLimit = filesystem.InlineEditLimit

// podFilesTab is a generic file browser over one pod container, backed by exec.
// The browser merges the panel source params (namespace/name) into every operation
// route, so the per-pod identity flows to each handler.
func podFilesTab() plugin.Panel {
	return plugin.Panel{
		Key: "files", Label: "Files", Icon: plugin.Lucide("folder"), Type: plugin.PanelFileBrowser,
		Source: &plugin.DataSource{RouteID: "kubernetes.pod.files.list", Params: podRefParams(map[string]string{"path": "/"})},
		Config: plugin.FileBrowserConfig{
			PathParam: "path",
			Routes: plugin.FileBrowserRoutes{
				Read:     "kubernetes.pod.files.read",
				Download: "kubernetes.pod.files.download",
				Write:    "kubernetes.pod.files.write",
				Mkdir:    "kubernetes.pod.files.mkdir",
				Rename:   "kubernetes.pod.files.rename",
				Delete:   "kubernetes.pod.files.delete",
				Search:   "kubernetes.pod.files.search",
			},
			Upload:   plugin.FileUploadConfig{RouteID: "kubernetes.pod.files.upload", FieldName: "files", Multiple: true, MaxBytes: plugin.MaxUploadBytes},
			Writable: true,
			Controls: []plugin.StreamControl{{
				Param: "container", Label: "Container",
				OptionsSource: &plugin.DataSource{RouteID: "kubernetes.pod.containers", Params: podRefParams(nil)},
			}},
		},
		VisibleWhen: runningPod(),
	}
}

func podUploadSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Upload", Fields: []plugin.Field{
		{Key: "files", Label: "Files", Type: plugin.FieldFile, Required: true},
	}}}}
}

func podFileTarget(rc *plugin.RequestContext) (*Session, string, string, string, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, "", "", "", err
	}
	ns, pod := rc.Param("namespace"), rc.Param("name")
	if err := validateNamespace(ns); err != nil {
		return nil, "", "", "", err
	}
	if err := validateName(pod); err != nil {
		return nil, "", "", "", err
	}
	return s, ns, pod, param(rc, "container"), nil
}

// podPath canonicalizes a pod file path to an absolute, traversal-free form.
func podPath(p string) string {
	if p = strings.TrimSpace(p); p == "" || p == "." {
		return "/"
	}
	clean := path.Clean("/" + strings.TrimPrefix(p, "/"))
	if clean == "." {
		clean = "/"
	}
	return clean
}

// cleanFileName rejects path separators and traversal so an upload/mkdir name can
// only land directly under the chosen directory.
func cleanFileName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\\") {
		return "", fmt.Errorf("%w: invalid file name", plugin.ErrInvalidInput)
	}
	return name, nil
}

func PodFilesList(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := podPath(rc.Param("path"))
	items, err := execfs.List(rc.Ctx, s.execFor(ns, pod, container), dir)
	if err != nil {
		return nil, err
	}
	return filesystem.FilePage{Items: items, Path: dir}, nil
}

func PodFileSearch(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	q, err := filesystem.ParseSearch(rc)
	if err != nil {
		return nil, err
	}
	return execfs.Search(rc.Ctx, s.execFor(ns, pod, container), podPath(rc.Param("path")), q)
}

func PodFileRead(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := podPath(rc.Param("path"))
	// One round-trip: the real byte size (stat, falling back to wc) on the first
	// line, then a preview read one byte past the cap so truncation is detectable.
	// The path is a positional arg ($1), never interpolated, so it can't inject shell.
	script := fmt.Sprintf(`s=$(stat -c %%s "$1" 2>/dev/null || wc -c < "$1" 2>/dev/null); printf '%%s\n' "$s"; head -c %d "$1"`, podFileReadLimit+1)
	out, err := s.execCapture(rc.Ctx, ns, pod, container, []string{"sh", "-c", script, "sh", p}, nil)
	if err != nil {
		return nil, err
	}
	return podFileContent(p, out), nil
}

// podFileContent splits the size probe from the preview bytes and classifies the
// result, mirroring the shared filesystem preview contract.
func podFileContent(p string, raw []byte) filesystem.FileContent {
	size, body := splitSizeProbe(raw)
	return filesystem.PreviewContent(p, size, body)
}

// splitSizeProbe separates the leading size line (always present, possibly empty)
// from the preview bytes that follow it.
func splitSizeProbe(raw []byte) (int64, []byte) {
	head, body, found := bytes.Cut(raw, []byte{'\n'})
	if !found {
		return 0, raw
	}
	size, _ := strconv.ParseInt(strings.TrimSpace(string(head)), 10, 64)
	return size, body
}

func PodFileDownload(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := podPath(rc.Param("path"))
	body, err := s.execStream(rc.Ctx, ns, pod, container, []string{"cat", "--", p})
	if err != nil {
		return nil, err
	}
	return podDownload(p, filesystem.Flag(rc.Param("inline")), body), nil
}

// podDownload builds the streamed download response. Size is -1 because the byte
// count is unknown up front (cat streams); a zero Size would be sent as
// Content-Length: 0 and truncate the body, breaking downloads and inline
// image/pdf/audio/video previews.
func podDownload(p string, inline bool, body io.ReadCloser) *plugin.Download {
	mimeType := filesystem.MimeFor(p)
	if mimeType == "" {
		// Sniff so extensionless media carries a real Content-Type for inline preview.
		mimeType, body = filesystem.SniffStream(body)
	}
	return &plugin.Download{Name: path.Base(p), MIME: mimeType, Size: -1, Inline: inline, Body: body}
}

func PodFileWrite(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := podPath(rc.Param("path"))
	var req struct {
		Content string `json:"content"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if err := filesystem.CheckInlineEditable(podFileSize(rc.Ctx, s, ns, pod, container, p)); err != nil {
		return nil, err
	}
	if err := execfs.Save(rc.Ctx, s.execFor(ns, pod, container), p, strings.NewReader(req.Content), int64(len(req.Content))); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// podFileSize reports a file's byte size, or -1 when it doesn't exist or can't
// be probed. The path is a positional arg, never interpolated.
func podFileSize(ctx context.Context, s *Session, ns, pod, container, p string) int64 {
	out, err := s.execCapture(ctx, ns, pod, container, []string{"sh", "-c", `[ -f "$1" ] && { stat -c %s "$1" 2>/dev/null || wc -c < "$1"; }`, "sh", p}, nil)
	if err != nil {
		return -1
	}
	size, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return -1
	}
	return size
}

func PodFileUpload(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := podPath(rc.Param("path"))
	files := rc.Uploads("files")
	if len(files) == 0 {
		return nil, fmt.Errorf("%w: no files uploaded", plugin.ErrInvalidInput)
	}
	names := make([]string, len(files))
	for i, file := range files {
		if names[i], err = cleanFileName(file.Filename); err != nil {
			return nil, err
		}
	}
	if err := execfs.CheckUpload(rc.Ctx, s.execFor(ns, pod, container), dir, names, filesystem.Flag(rc.Param("overwrite"))); err != nil {
		return nil, err
	}
	stored := make([]plugin.StoredFile, len(files))
	for i, file := range files {
		src, err := file.Open()
		if err != nil {
			return nil, apiErr(err)
		}
		counted := &plugin.CountingReader{Reader: src}
		_, err = podWriteFile(rc.Ctx, s, ns, pod, container, path.Join(dir, names[i]), counted, file.Size)
		_ = src.Close()
		if err != nil {
			return nil, err
		}
		stored[i] = plugin.StoredFile{Name: names[i], Size: counted.N}
	}
	return plugin.UploadResult{OK: true, Files: stored}, nil
}

func PodFileMkdir(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	dir := podPath(rc.Param("path"))
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanFileName(req.Name)
	if err != nil {
		return nil, err
	}
	if err := execfs.Mkdir(rc.Ctx, s.execFor(ns, pod, container), path.Join(dir, name)); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func PodFileRename(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p := podPath(rc.Param("path"))
	if p == "/" {
		return nil, fmt.Errorf("%w: refusing to rename the root directory", plugin.ErrInvalidInput)
	}
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name, err := cleanFileName(req.Name)
	if err != nil {
		return nil, err
	}
	if err := execfs.Rename(rc.Ctx, s.execFor(ns, pod, container), p, path.Join(path.Dir(p), name)); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func PodFileDelete(rc *plugin.RequestContext) (any, error) {
	s, ns, pod, container, err := podFileTarget(rc)
	if err != nil {
		return nil, err
	}
	p, err := execfs.DeletePath(rc.Param("path"))
	if err != nil {
		return nil, err
	}
	if err := execfs.Delete(rc.Ctx, s.execFor(ns, pod, container), p, filesystem.Flag(rc.Param("recursive"))); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

func podWriteFile(ctx context.Context, s *Session, ns, pod, container, p string, src io.Reader, size int64) (any, error) {
	if err := execfs.Write(ctx, s.execFor(ns, pod, container), p, src, size); err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, nil
}

// execCapture runs a non-interactive command in a pod container and returns its
// stdout, surfacing stderr on a non-zero exit.
// execFor binds execCapture to one container for the shared exec file helpers.
func (s *Session) execFor(ns, pod, container string) execfs.Exec {
	return func(ctx context.Context, argv []string, stdin io.Reader) ([]byte, error) {
		return s.execCapture(ctx, ns, pod, container, argv, stdin)
	}
}

func (s *Session) execCapture(ctx context.Context, ns, pod, container string, command []string, stdin io.Reader) ([]byte, error) {
	opts := &corev1.PodExecOptions{
		Container: container,
		Command:   command,
		Stdin:     stdin != nil,
		Stdout:    true,
		Stderr:    true,
	}
	// Writes carry bulk binary stdin; force SPDY (WS-first truncates large stdin).
	executor, err := s.executorFor(ns, pod, opts, stdin != nil)
	if err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	if err := executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdin: stdin, Stdout: &stdout, Stderr: &stderr}); err != nil {
		if execMissingTool(err) {
			return nil, errNoShell
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return stdout.Bytes(), fmt.Errorf("%w: %s", plugin.ErrUnavailable, msg)
		}
		return stdout.Bytes(), apiErr(err)
	}
	return stdout.Bytes(), nil
}

// errNoShell is returned when the container lacks the coreutils the exec-backed
// file browser needs (e.g. a distroless image); kubectl cp fails the same way.
var errNoShell = fmt.Errorf("%w: this container has no shell or file utilities (e.g. a distroless image), so file browsing is unavailable", plugin.ErrNotSupported)

func execMissingTool(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "executable file not found") ||
		(strings.Contains(s, "exec:") && strings.Contains(s, "no such file or directory"))
}

// execStream runs a command and streams its stdout, for downloads.
func (s *Session) execStream(ctx context.Context, ns, pod, container string, command []string) (io.ReadCloser, error) {
	opts := &corev1.PodExecOptions{Container: container, Command: command, Stdout: true}
	executor, err := s.podExecutor(ns, pod, opts)
	if err != nil {
		return nil, err
	}
	pr, pw := io.Pipe()
	plugin.Go("kubernetes exec stream", func() {
		defer func() { _ = pw.CloseWithError(plugin.ErrPanicked) }()
		_ = pw.CloseWithError(executor.StreamWithContext(ctx, remotecommand.StreamOptions{Stdout: pw}))
	})
	return pr, nil
}
