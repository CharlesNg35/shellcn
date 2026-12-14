package dockerengine

import (
	"archive/tar"
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/registry"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// killSignals is the allow-list of signals the kill action accepts. Constraining
// it keeps an arbitrary value from reaching the daemon and gives the form a
// closed vocabulary.
var killSignals = []string{
	"SIGKILL", "SIGTERM", "SIGINT", "SIGHUP", "SIGQUIT", "SIGUSR1", "SIGUSR2", "SIGSTOP", "SIGCONT",
}

func PauseContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerPause(rc.Ctx, rc.Param("id"), dockerclient.ContainerPauseOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func UnpauseContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerUnpause(rc.Ctx, rc.Param("id"), dockerclient.ContainerUnpauseOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

// KillContainer sends a signal to a container, defaulting to SIGKILL.
func KillContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Signal string `json:"signal"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	signal, err := normalizeKillSignal(req.Signal)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerKill(rc.Ctx, rc.Param("id"), dockerclient.ContainerKillOptions{Signal: signal})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RenameContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name string `json:"name" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if err := validateResourceName(name); err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerRename(rc.Ctx, rc.Param("id"), dockerclient.ContainerRenameOptions{NewName: name})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func TagImage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Target string `json:"target" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(req.Target)
	if target == "" {
		return nil, fmt.Errorf("%w: target reference is required", plugin.ErrInvalidInput)
	}
	source := strings.TrimSpace(rc.Param("id"))
	if source == "" {
		return nil, fmt.Errorf("%w: source image is required", plugin.ErrInvalidInput)
	}
	_, err = s.cli.ImageTag(rc.Ctx, dockerclient.ImageTagOptions{Source: source, Target: target})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

// PushImage pushes an image reference to a registry, optionally authenticating.
func PushImage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Image    string `json:"image"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	ref := strings.TrimSpace(cmp.Or(strings.TrimSpace(req.Image), strings.TrimSpace(rc.Param("id"))))
	if ref == "" {
		return nil, fmt.Errorf("%w: image reference is required", plugin.ErrInvalidInput)
	}
	auth, err := s.pushAuth(ref, req.Username, req.Password)
	if err != nil {
		return nil, err
	}
	typed := strings.TrimSpace(req.Username) != ""
	resp, err := s.cli.ImagePush(rc.Ctx, ref, dockerclient.ImagePushOptions{RegistryAuth: auth})
	if err != nil {
		return nil, s.pushErr(ref, typed, err)
	}
	defer func() { _ = resp.Close() }()
	if err := resp.Wait(rc.Ctx); err != nil {
		return nil, s.pushErr(ref, typed, err)
	}
	return ActionResult{OK: true}, nil
}

// BuildImage builds an image from an inline Dockerfile, tagging the result.
func BuildImage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Tag        string `json:"tag" validate:"required"`
		Dockerfile string `json:"dockerfile" validate:"required"`
		Pull       bool   `json:"pull"`
		NoCache    bool   `json:"no_cache"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	tag := strings.TrimSpace(req.Tag)
	if tag == "" {
		return nil, fmt.Errorf("%w: image tag is required", plugin.ErrInvalidInput)
	}
	if strings.TrimSpace(req.Dockerfile) == "" {
		return nil, fmt.Errorf("%w: Dockerfile is required", plugin.ErrInvalidInput)
	}
	const dockerfileName = "Dockerfile"
	ctxTar, err := tarDockerfile(dockerfileName, req.Dockerfile)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ImageBuild(rc.Ctx, ctxTar, dockerclient.ImageBuildOptions{
		Tags:        []string{tag},
		Dockerfile:  dockerfileName,
		Remove:      true,
		ForceRemove: true,
		PullParent:  req.Pull,
		NoCache:     req.NoCache,
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	defer func() { _ = res.Body.Close() }()
	output, buildErr := collectBuildOutput(res.Body)
	if buildErr != nil {
		return nil, buildErr
	}
	return BuildResult{OK: true, Tag: tag, Output: output}, nil
}

// BuildResult carries the collected daemon build log back to the generic toast.
type BuildResult struct {
	OK     bool   `json:"ok"`
	Tag    string `json:"tag"`
	Output string `json:"output,omitempty"`
}

func ConnectNetwork(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Container string `json:"container" validate:"required"`
		Aliases   string `json:"aliases"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(req.Container)
	if err := validateResourceName(target); err != nil {
		return nil, err
	}
	var endpoint *network.EndpointSettings
	if aliases := nonEmptyLines(req.Aliases); len(aliases) > 0 {
		endpoint = &network.EndpointSettings{Aliases: aliases}
	}
	_, err = s.cli.NetworkConnect(rc.Ctx, rc.Param("id"), dockerclient.NetworkConnectOptions{
		Container:      target,
		EndpointConfig: endpoint,
	})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func DisconnectNetwork(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Container string `json:"container" validate:"required"`
		Force     bool   `json:"force"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	target := strings.TrimSpace(req.Container)
	if err := validateResourceName(target); err != nil {
		return nil, err
	}
	_, err = s.cli.NetworkDisconnect(rc.Ctx, rc.Param("id"), dockerclient.NetworkDisconnectOptions{
		Container: target,
		Force:     req.Force,
	})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

// ComposeResult summarises how many of a project's containers an op touched.
type ComposeResult struct {
	OK        bool `json:"ok"`
	Affected  int  `json:"affected"`
	Succeeded int  `json:"succeeded"`
}

// ComposeUp starts every container belonging to a Compose project. The daemon
// has no Compose engine, so the project lifecycle orchestrates over its
// existing (label-derived) containers rather than reading a Compose file.
func ComposeUp(rc *plugin.RequestContext) (any, error) {
	return composeEach(rc, "start", func(s *Session, id string) error {
		_, err := s.cli.ContainerStart(rc.Ctx, id, dockerclient.ContainerStartOptions{})
		return err
	})
}

// ComposeStop stops every container of a Compose project, keeping them.
func ComposeStop(rc *plugin.RequestContext) (any, error) {
	return composeEach(rc, "stop", func(s *Session, id string) error {
		_, err := s.cli.ContainerStop(rc.Ctx, id, dockerclient.ContainerStopOptions{})
		return err
	})
}

// ComposeRestart restarts every container of a Compose project.
func ComposeRestart(rc *plugin.RequestContext) (any, error) {
	return composeEach(rc, "restart", func(s *Session, id string) error {
		_, err := s.cli.ContainerRestart(rc.Ctx, id, dockerclient.ContainerRestartOptions{})
		return err
	})
}

// ComposeDown stops and removes every container belonging to a Compose project.
func ComposeDown(rc *plugin.RequestContext) (any, error) {
	return composeEach(rc, "remove", func(s *Session, id string) error {
		_, _ = s.cli.ContainerStop(rc.Ctx, id, dockerclient.ContainerStopOptions{})
		_, err := s.cli.ContainerRemove(rc.Ctx, id, dockerclient.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
		// A container started with --rm self-removes on stop, so a follow-up
		// remove can race to a not-found or an in-progress conflict; the
		// teardown still succeeded.
		if cerrdefs.IsNotFound(err) || cerrdefs.IsConflict(err) {
			return nil
		}
		return err
	})
}

// composeEach applies op to every container of the project. The audit
// records which containers were done and which failed with the daemon's own
// words; the client sees each failure only as the public text of its class.
// When every container failed the same way (the daemon or the agent is down,
// access is denied) the run keeps that class; a mixed or partial run is a
// conflict naming each failed container.
func composeEach(rc *plugin.RequestContext, verb string, op func(*Session, string) error) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	members, err := composeMembers(rc, s, rc.Param("project"))
	if err != nil {
		return nil, err
	}
	res := ComposeResult{Affected: len(members)}
	var done, failed, shown []string
	var errs []error
	for _, m := range members {
		if err := op(s, m.id); err != nil {
			cerr := DockerErr(err)
			errs = append(errs, cerr)
			failed = append(failed, m.name+" ("+daemonReason(err)+")")
			shown = append(shown, m.name+" ("+publicReason(cerr)+")")
			continue
		}
		done = append(done, m.name)
		res.Succeeded++
	}
	rc.AuditDetail("done", plugin.AuditCountedList(done))
	rc.AuditDetail("failed", plugin.AuditCountedList(failed))
	switch {
	case len(errs) == 0:
		res.OK = true
		return res, nil
	case len(errs) == len(members) && sameClass(errs):
		return res, fmt.Errorf("could not %s any of the %d containers: %w", verb, len(members), errs[0])
	}
	return res, fmt.Errorf("%w: could not %s %d of %d containers: %s", plugin.ErrConflict, verb, len(failed), res.Affected, plugin.AuditList(shown))
}

// publicReason is what a client may read about one container's failure: the
// message of a class the API exposes (not found, unavailable, the agent is
// offline), never an internal error's own text.
func publicReason(err error) string {
	if status, ok := plugin.HTTPStatusFor(err); ok && plugin.ExposesStatus(status) {
		return plugin.UserMessage(err)
	}
	return "internal error"
}

func sameClass(errs []error) bool {
	first, _ := plugin.HTTPStatusFor(errs[0])
	for _, err := range errs[1:] {
		if status, _ := plugin.HTTPStatusFor(err); status != first {
			return false
		}
	}
	return true
}

type composeMember struct{ id, name string }

func composeMembers(rc *plugin.RequestContext, s *Session, project string) ([]composeMember, error) {
	project = strings.TrimSpace(project)
	if project == "" {
		return nil, fmt.Errorf("%w: compose project is required", plugin.ErrInvalidInput)
	}
	list, err := s.cli.ContainerList(rc.Ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, DockerErr(err)
	}
	members := make([]composeMember, 0, len(list.Items))
	for _, c := range list.Items {
		if c.Labels[ComposeProjectLabel] == project {
			members = append(members, composeMember{id: c.ID, name: firstName(c.Names, shortID(c.ID))})
		}
	}
	if len(members) == 0 {
		return nil, fmt.Errorf("%w: no containers for compose project %q", plugin.ErrNotFound, project)
	}
	return members, nil
}

// daemonReason is the daemon's own message for one failed container, without
// the client's "Error response from daemon" lead-in.
func daemonReason(err error) string {
	return strings.TrimPrefix(err.Error(), "Error response from daemon: ")
}

// normalizeKillSignal upper-cases, normalises (SIG prefix), and validates the
// requested signal against the allow-list, defaulting to SIGKILL.
func normalizeKillSignal(raw string) (string, error) {
	raw = strings.ToUpper(strings.TrimSpace(raw))
	if raw == "" {
		return "SIGKILL", nil
	}
	if !strings.HasPrefix(raw, "SIG") {
		raw = "SIG" + raw
	}
	for _, allowed := range killSignals {
		if raw == allowed {
			return raw, nil
		}
	}
	return "", fmt.Errorf("%w: unsupported kill signal %q", plugin.ErrInvalidInput, raw)
}

// validateResourceName rejects empty or whitespace-bearing container/network
// references before they reach the daemon.
func validateResourceName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is required", plugin.ErrInvalidInput)
	}
	if strings.ContainsAny(name, " \t\n\r/") {
		return fmt.Errorf("%w: invalid name %q", plugin.ErrInvalidInput, name)
	}
	return nil
}

// encodeRegistryAuth base64-encodes registry credentials for the push header.
// It returns "" when no credentials were supplied so the daemon falls back to
// its configured auth. Credentials are never logged.
func encodeRegistryAuth(username, password string) (string, error) {
	username = strings.TrimSpace(username)
	if username == "" && password == "" {
		return "", nil
	}
	cfg := registry.AuthConfig{Username: username, Password: password}
	buf, err := json.Marshal(cfg)
	if err != nil {
		return "", fmt.Errorf("%w: encode registry auth", plugin.ErrInvalidInput)
	}
	return base64.URLEncoding.EncodeToString(buf), nil
}

// tarDockerfile wraps an inline Dockerfile in a tar build context.
func tarDockerfile(name, content string) (io.Reader, error) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	body := []byte(content)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
		return nil, fmt.Errorf("%w: build context: %w", plugin.ErrUnavailable, err)
	}
	if _, err := tw.Write(body); err != nil {
		return nil, fmt.Errorf("%w: build context: %w", plugin.ErrUnavailable, err)
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("%w: build context: %w", plugin.ErrUnavailable, err)
	}
	return &buf, nil
}

// collectBuildOutput drains the daemon's streamed build log, surfacing a build
// error reported mid-stream (the HTTP call itself succeeds even when the build
// fails).
func collectBuildOutput(r io.Reader) (string, error) {
	dec := json.NewDecoder(r)
	var out strings.Builder
	for {
		var msg struct {
			Stream string `json:"stream"`
			Error  string `json:"error"`
		}
		if err := dec.Decode(&msg); err != nil {
			if err == io.EOF {
				break
			}
			return out.String(), nil
		}
		if msg.Error != "" {
			return out.String(), fmt.Errorf("%w: %s", plugin.ErrInvalidInput, strings.TrimSpace(msg.Error))
		}
		out.WriteString(msg.Stream)
	}
	return out.String(), nil
}

func KillContainerSchema() *plugin.Schema {
	options := make([]plugin.Option, 0, len(killSignals))
	for _, sig := range killSignals {
		options = append(options, plugin.Option{Label: sig, Value: sig})
	}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Kill", Fields: []plugin.Field{
		{Key: "signal", Label: "Signal", Type: plugin.FieldSelect, Default: "SIGKILL", Options: options, Help: "Signal to send to the container's main process."},
	}}}}
}

func RenameContainerSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Rename", Fields: []plugin.Field{
		{Key: "name", Label: "New name", Type: plugin.FieldText, Required: true, Placeholder: "web", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[A-Za-z0-9][A-Za-z0-9_.-]*$`, Message: "Use letters, numbers, dots, underscores, or dashes."}}},
	}}}}
}

func ImageTagSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Tag", Fields: []plugin.Field{
		{Key: "target", Label: "Target reference", Type: plugin.FieldText, Required: true, Placeholder: "registry.example.com/app:1.0", Help: "New repository:tag for this image."},
	}}}}
}

func ImagePushSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Push", Fields: []plugin.Field{
		{Key: "image", Label: "Image reference", Type: plugin.FieldText, Placeholder: "registry.example.com/app:1.0", Help: "Reference to push. Defaults to the selected image."},
		{Key: "username", Label: "Registry username", Type: plugin.FieldText, Placeholder: "robot$ci", Help: "Leave blank to push anonymously, or with the stored login for the registry when this connection allows pushes with stored registry logins."},
		{Key: "password", Label: "Registry password", Type: plugin.FieldPassword, Secret: true},
	}}}}
}

func ImageBuildSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Build", Fields: []plugin.Field{
		{Key: "tag", Label: "Image tag", Type: plugin.FieldText, Required: true, Placeholder: "app:latest"},
		{Key: "dockerfile", Label: "Dockerfile", Type: plugin.FieldTextarea, Required: true, Placeholder: "FROM alpine:3.20\nRUN echo hello"},
		{Key: "pull", Label: "Always pull base image", Type: plugin.FieldToggle},
		{Key: "no_cache", Label: "No cache", Type: plugin.FieldToggle},
	}}}}
}

func NetworkConnectSchema(containersRouteID string) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Connect", Fields: []plugin.Field{
		{Key: "container", Label: "Container", Type: plugin.FieldSelect, Required: true, Placeholder: "Select a container", OptionsSource: &plugin.DataSource{RouteID: containersRouteID}, Help: "Container to attach to this network."},
		{Key: "aliases", Label: "Network aliases", Type: plugin.FieldTextarea, Placeholder: "api\ninternal", Help: "Optional DNS aliases, one per line."},
	}}}}
}

func NetworkDisconnectSchema(containersRouteID string) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Disconnect", Fields: []plugin.Field{
		{Key: "container", Label: "Container", Type: plugin.FieldSelect, Required: true, Placeholder: "Select a container", OptionsSource: &plugin.DataSource{RouteID: containersRouteID}},
		{Key: "force", Label: "Force", Type: plugin.FieldToggle, Help: "Force the container to disconnect even if it is running."},
	}}}}
}
