package dockerengine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	shellquote "github.com/kballard/go-shellquote"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/api/types/volume"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/plugins/shared/termshell"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Row is one generic record returned by the shared handlers.
type Row = plugin.TableRow

// Compose labels group containers into a project and record where it was
// started from.
const (
	ComposeProjectLabel     = "com.docker.compose.project"
	ComposeWorkingDirLabel  = "com.docker.compose.project.working_dir"
	ComposeConfigFilesLabel = "com.docker.compose.project.config_files"
)

type ActionResult struct {
	OK bool `json:"ok"`
}

type CreateContainerResult struct {
	OK       bool     `json:"ok"`
	ID       string   `json:"id"`
	Name     string   `json:"name,omitempty"`
	Started  bool     `json:"started"`
	Warnings []string `json:"warnings,omitempty"`
}

type CreateContainerRequest struct {
	Name           string `json:"name"`
	Image          string `json:"image" validate:"required"`
	Pull           *bool  `json:"pull"`
	Start          *bool  `json:"start"`
	Command        string `json:"command"`
	Entrypoint     string `json:"entrypoint"`
	User           string `json:"user"`
	WorkingDir     string `json:"working_dir"`
	Env            string `json:"env"`
	Ports          string `json:"ports"`
	Binds          string `json:"binds"`
	Network        string `json:"network"`
	Restart        string `json:"restart"`
	RestartRetries int    `json:"restart_retries"`
	TTY            bool   `json:"tty"`
	OpenStdin      bool   `json:"open_stdin"`
}

func sess(rc *plugin.RequestContext) (*Session, error) {
	return Unwrap(rc.Session)
}

// sessionCacheIdle drops a session's entry once nothing has asked for it for
// this long, so closed connections don't accumulate.
const sessionCacheIdle = 10 * time.Minute

// SessionCache memoizes one expensive daemon lookup per session behind a TTL and
// a single-flight lock, so the panels open on a connection share one round trip
// instead of each issuing their own.
type SessionCache[T any] struct {
	TTL     time.Duration
	mu      sync.Mutex
	entries map[*Session]*sessionCacheEntry[T]
}

type sessionCacheEntry[T any] struct {
	mu    sync.Mutex
	value T
	at    time.Time
	used  time.Time
}

// Get returns the cached value, loading it when older than the TTL.
func (c *SessionCache[T]) Get(s *Session, load func() (T, error)) (T, error) {
	return c.load(s, time.Now().Add(-c.TTL), load)
}

// Refresh reloads the value regardless of its age, unless another caller has
// already refreshed it while this one waited.
func (c *SessionCache[T]) Refresh(s *Session, load func() (T, error)) (T, error) {
	return c.load(s, time.Now(), load)
}

// Invalidate makes the next Get reload, after a change the cache cannot see.
func (c *SessionCache[T]) Invalidate(s *Session) {
	e := c.entry(s)
	e.mu.Lock()
	e.at = time.Time{}
	e.mu.Unlock()
}

func (c *SessionCache[T]) load(s *Session, freshAfter time.Time, load func() (T, error)) (T, error) {
	e := c.entry(s)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.at.After(freshAfter) {
		return e.value, nil
	}
	value, err := load()
	if err != nil {
		var zero T
		return zero, err
	}
	e.value, e.at = value, time.Now()
	return value, nil
}

func (c *SessionCache[T]) entry(s *Session) *sessionCacheEntry[T] {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = map[*Session]*sessionCacheEntry[T]{}
	}
	for key, entry := range c.entries {
		if key != s && now.Sub(entry.used) > sessionCacheIdle {
			delete(c.entries, key)
		}
	}
	e := c.entries[s]
	if e == nil {
		e = &sessionCacheEntry[T]{}
		c.entries[s] = e
	}
	e.used = now
	return e
}

func ListContainers(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerList(rc.Ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, DockerErr(err)
	}
	return PageRows(rc, ContainerRows(res.Items))
}

func ListImages(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ImageList(rc.Ctx, dockerclient.ImageListOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	return PageRows(rc, ImageRows(res.Items))
}

func ListVolumes(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.VolumeList(rc.Ctx, dockerclient.VolumeListOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	refs, err := volumeRefCounts(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return PageRows(rc, VolumeRows(res.Items, refs, volumeSizes(rc.Ctx, s)))
}

func ListNetworks(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.NetworkList(rc.Ctx, dockerclient.NetworkListOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	return PageRows(rc, NetworkRows(res.Items))
}

func ListCompose(rc *plugin.RequestContext) (any, error) {
	rows, err := composeRows(rc)
	if err != nil {
		return nil, err
	}
	return PageRows(rc, rows)
}

func ContainerOverview(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	return containerOverviewForID(rc.Ctx, s, rc.Param("id"))
}

func ImageOverview(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ImageInspect(rc.Ctx, rc.Param("id"))
	if err != nil {
		return nil, DockerErr(err)
	}
	return pickStruct(res, "Id", "RepoTags", "RepoDigests", "Created", "Size", "VirtualSize", "Architecture", "Os", "DockerVersion", "Author", "Comment"), nil
}

func VolumeOverview(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.VolumeInspect(rc.Ctx, rc.Param("id"), dockerclient.VolumeInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	refs, err := volumeRefCounts(rc.Ctx, s)
	if err != nil {
		return nil, DockerErr(err)
	}
	return volumeOverviewRow(res.Volume, refs, volumeSizes(rc.Ctx, s)), nil
}

func NetworkOverview(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.NetworkInspect(rc.Ctx, rc.Param("id"), dockerclient.NetworkInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	n := res.Network
	return Row{
		"id":         shortID(n.ID),
		"name":       n.Name,
		"driver":     n.Driver,
		"scope":      n.Scope,
		"created":    n.Created.Format(time.RFC3339),
		"internal":   n.Internal,
		"attachable": n.Attachable,
		"ingress":    n.Ingress,
		"containers": len(n.Containers),
		"services":   len(n.Services),
		"labels":     n.Labels,
	}, nil
}

func ComposeOverview(rc *plugin.RequestContext) (any, error) {
	rows, err := composeRows(rc)
	if err != nil {
		return nil, err
	}
	project := rc.Param("project")
	for _, r := range rows {
		if r["name"] == project {
			return r, nil
		}
	}
	return nil, plugin.ErrNotFound
}

func ComposeContainers(rc *plugin.RequestContext) (any, error) {
	rows, err := containersForCompose(rc, rc.Param("project"))
	if err != nil {
		return nil, err
	}
	return PageRows(rc, rows)
}

func ComposeServices(rc *plugin.RequestContext) (any, error) {
	containers, err := containersForCompose(rc, rc.Param("project"))
	if err != nil {
		return nil, err
	}
	services := map[string]Row{}
	for _, c := range containers {
		name, _ := c["composeService"].(string)
		if name == "" {
			name = "(default)"
		}
		r, ok := services[name]
		if !ok {
			r = Row{"name": name, "image": c["image"], "containers": 0, "running": 0, "ports": c["ports"]}
			services[name] = r
		}
		r["containers"] = r["containers"].(int) + 1
		if c["state"] == "running" {
			r["running"] = r["running"].(int) + 1
		}
		if r["ports"] == "" {
			r["ports"] = c["ports"]
		}
	}
	rows := make([]Row, 0, len(services))
	for _, r := range services {
		rows = append(rows, r)
	}
	return PageRows(rc, rows)
}

func InspectContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerInspect(rc.Ctx, rc.Param("id"), dockerclient.ContainerInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	return rawOrValue(res.Raw, res.Container)
}

func InspectImage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ImageInspect(rc.Ctx, rc.Param("id"))
	if err != nil {
		return nil, DockerErr(err)
	}
	return res, nil
}

func InspectVolume(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.VolumeInspect(rc.Ctx, rc.Param("id"), dockerclient.VolumeInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	return rawOrValue(res.Raw, res.Volume)
}

func InspectNetwork(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.NetworkInspect(rc.Ctx, rc.Param("id"), dockerclient.NetworkInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	return rawOrValue(res.Raw, res.Network)
}

func ContainerEnv(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerInspect(rc.Ctx, rc.Param("id"), dockerclient.ContainerInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	var rows []Row
	if res.Container.Config != nil {
		for _, env := range res.Container.Config.Env {
			key, value, _ := strings.Cut(env, "=")
			rows = append(rows, Row{
				"key":         key,
				"value":       value,
				plugin.RowRef: plugin.ResourceIdentity{Kind: "env", Name: key, UID: key},
			})
		}
	}
	sort.Slice(rows, func(i, j int) bool { return fmt.Sprint(rows[i]["key"]) < fmt.Sprint(rows[j]["key"]) })
	return PageRows(rc, rows)
}

func ContainerMounts(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerInspect(rc.Ctx, rc.Param("id"), dockerclient.ContainerInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	rows := make([]Row, 0, len(res.Container.Mounts))
	for i, m := range res.Container.Mounts {
		name := m.Name
		if name == "" {
			name = m.Source
		}
		uid := fmt.Sprintf("%d:%s:%s", i, m.Source, m.Destination)
		rows = append(rows, Row{
			"type":        string(m.Type),
			"name":        name,
			"source":      m.Source,
			"destination": m.Destination,
			"mode":        m.Mode,
			"rw":          m.RW,
			"propagation": string(m.Propagation),
			plugin.RowRef: plugin.ResourceIdentity{Kind: "mount", Name: name, UID: uid},
		})
	}
	return PageRows(rc, rows)
}

func CreateContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var in CreateContainerRequest
	if err := rc.Bind(&in); err != nil {
		return nil, err
	}
	in.Image = strings.TrimSpace(in.Image)
	if in.Image == "" {
		return nil, fmt.Errorf("%w: image is required", plugin.ErrInvalidInput)
	}
	env, err := parseEnvLines(in.Env)
	if err != nil {
		return nil, err
	}
	exposed, bindings, err := parsePublishedPorts(in.Ports)
	if err != nil {
		return nil, err
	}
	restart, err := parseRestartPolicy(in.Restart, in.RestartRetries)
	if err != nil {
		return nil, err
	}
	if boolDefault(in.Pull, true) {
		pull, err := s.cli.ImagePull(rc.Ctx, in.Image, dockerclient.ImagePullOptions{})
		if err != nil {
			return nil, DockerErr(err)
		}
		if err := pull.Wait(rc.Ctx); err != nil {
			_ = pull.Close()
			return nil, DockerErr(err)
		}
		if err := pull.Close(); err != nil {
			return nil, DockerErr(err)
		}
	}
	cmd, err := shellFields("command", in.Command)
	if err != nil {
		return nil, err
	}
	entrypoint, err := shellFields("entrypoint", in.Entrypoint)
	if err != nil {
		return nil, err
	}
	cfg := &container.Config{
		Image:        in.Image,
		Cmd:          cmd,
		Entrypoint:   entrypoint,
		Env:          env,
		ExposedPorts: exposed,
		User:         strings.TrimSpace(in.User),
		WorkingDir:   strings.TrimSpace(in.WorkingDir),
		Tty:          in.TTY,
		OpenStdin:    in.OpenStdin,
	}
	host := &container.HostConfig{
		Binds:         nonEmptyLines(in.Binds),
		PortBindings:  bindings,
		RestartPolicy: restart,
	}
	var networking *network.NetworkingConfig
	if n := strings.TrimSpace(in.Network); n != "" {
		host.NetworkMode = container.NetworkMode(n)
		networking = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{n: {}}}
	}
	created, err := s.cli.ContainerCreate(rc.Ctx, dockerclient.ContainerCreateOptions{
		Config:           cfg,
		HostConfig:       host,
		NetworkingConfig: networking,
		Name:             strings.TrimSpace(in.Name),
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	started := false
	if boolDefault(in.Start, true) {
		if _, err := s.cli.ContainerStart(rc.Ctx, created.ID, dockerclient.ContainerStartOptions{}); err != nil {
			return nil, DockerErr(err)
		}
		started = true
	}
	return CreateContainerResult{
		OK:       true,
		ID:       shortID(created.ID),
		Name:     strings.TrimSpace(in.Name),
		Started:  started,
		Warnings: created.Warnings,
	}, nil
}

func StartContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerStart(rc.Ctx, rc.Param("id"), dockerclient.ContainerStartOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func StopContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerStop(rc.Ctx, rc.Param("id"), dockerclient.ContainerStopOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RestartContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerRestart(rc.Ctx, rc.Param("id"), dockerclient.ContainerRestartOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RemoveContainer(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ContainerRemove(rc.Ctx, rc.Param("id"), dockerclient.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RemoveImage(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.ImageRemove(rc.Ctx, rc.Param("id"), dockerclient.ImageRemoveOptions{Force: true, PruneChildren: true})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RemoveVolume(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.VolumeRemove(rc.Ctx, rc.Param("id"), dockerclient.VolumeRemoveOptions{Force: true})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func RemoveNetwork(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	_, err = s.cli.NetworkRemove(rc.Ctx, rc.Param("id"), dockerclient.NetworkRemoveOptions{})
	return ActionResult{OK: err == nil}, DockerErr(err)
}

func ImagePullSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Image", Fields: []plugin.Field{
		{Key: "image", Label: "Image", Type: plugin.FieldAutocomplete, Required: true, Placeholder: "nginx:latest", Help: "Image reference (repository:tag)."},
	}}}}
}

func VolumeCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Volume", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true, Validators: nameValidators()},
		{Key: "driver", Label: "Driver", Type: plugin.FieldAutocomplete, Default: "local", Placeholder: "local", Options: []plugin.Option{{Label: "Local", Value: "local"}}, Help: "Volume driver. Use local unless a custom volume plugin is installed."},
	}}}}
}

func NetworkCreateSchema() *plugin.Schema {
	return networkCreateSchema(plugin.Field{
		Key:     "driver",
		Label:   "Driver",
		Type:    plugin.FieldSelect,
		Default: "bridge",
		Options: dockerNetworkDriverOptions(),
		Help:    "Network driver.",
	})
}

func PodmanNetworkCreateSchema() *plugin.Schema {
	return networkCreateSchema(plugin.Field{
		Key:         "driver",
		Label:       "Driver",
		Type:        plugin.FieldAutocomplete,
		Default:     "bridge",
		Placeholder: "bridge",
		Options:     podmanNetworkDriverOptions(),
		Help:        "Network driver. Custom netavark plugin driver names are accepted.",
	})
}

func networkCreateSchema(driver plugin.Field) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Network", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true, Validators: nameValidators()},
		driver,
	}}}}
}

func nameValidators() []plugin.Validator {
	return []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[A-Za-z0-9][A-Za-z0-9_.-]*$`, Message: "Use letters, numbers, dots, underscores, or dashes."}}
}

func dockerNetworkDriverOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "Bridge", Value: "bridge"},
		{Label: "Overlay", Value: "overlay"},
		{Label: "Macvlan", Value: "macvlan"},
		{Label: "IPvlan", Value: "ipvlan"},
	}
}

func podmanNetworkDriverOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "Bridge", Value: "bridge"},
		{Label: "Macvlan", Value: "macvlan"},
		{Label: "IPvlan", Value: "ipvlan"},
	}
}

func CreateVolume(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name   string `json:"name" validate:"required"`
		Driver string `json:"driver"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if err := validateResourceName(name); err != nil {
		return nil, err
	}
	if _, err := s.cli.VolumeCreate(rc.Ctx, dockerclient.VolumeCreateOptions{Name: name, Driver: strings.TrimSpace(req.Driver)}); err != nil {
		return nil, DockerErr(err)
	}
	return ActionResult{OK: true}, nil
}

func CreateNetwork(rc *plugin.RequestContext) (any, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Name   string `json:"name" validate:"required"`
		Driver string `json:"driver"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	if err := validateResourceName(name); err != nil {
		return nil, err
	}
	if _, err := s.cli.NetworkCreate(rc.Ctx, name, dockerclient.NetworkCreateOptions{Driver: strings.TrimSpace(req.Driver)}); err != nil {
		return nil, DockerErr(err)
	}
	return ActionResult{OK: true}, nil
}

func LogsStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamLogs, Params: streamParams(rc)})
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()
	_, err = io.Copy(client, ch)
	if errors.Is(err, io.EOF) || rc.Ctx.Err() != nil || client.Context().Err() != nil {
		return nil
	}
	return err
}

func ExecStream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal, Params: streamParams(rc)})
	if err != nil {
		termshell.WriteExecError(client, err)
		return err
	}
	defer func() { _ = ch.Close() }()

	if err := plugin.ServeTerminal(client, ch); err != nil {
		termshell.WriteExecError(client, err)
		return err
	}
	return nil
}

func WatchEvents(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(rc.Ctx)
	defer cancel()
	result := s.cli.Events(ctx, dockerclient.EventsListOptions{
		Filters: make(dockerclient.Filters).Add("type", string(events.ContainerEventType)),
	})
	enc := json.NewEncoder(client)
	for {
		select {
		case <-client.Context().Done():
			return nil
		case err, ok := <-result.Err:
			if !ok {
				return nil
			}
			if err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
				return nil
			}
			return DockerErr(err)
		case msg, ok := <-result.Messages:
			if !ok {
				return nil
			}
			ev := resourceEventFromDocker(msg)
			if ev == nil {
				continue
			}
			if err := enc.Encode(ev); err != nil {
				return err
			}
		}
	}
}

func (s *Session) openLogs(ctx context.Context, params map[string]string) (plugin.Channel, error) {
	id := params["id"]
	if id == "" {
		return nil, fmt.Errorf("%w: container id is required", plugin.ErrInvalidInput)
	}
	inspect, err := s.cli.ContainerInspect(ctx, id, dockerclient.ContainerInspectOptions{})
	if err != nil {
		return nil, DockerErr(err)
	}
	stdout, stderr := logStreams(params["stream"])
	logs, err := s.cli.ContainerLogs(ctx, id, dockerclient.ContainerLogsOptions{
		ShowStdout: stdout,
		ShowStderr: stderr,
		Follow:     boolParam(params, "follow", true),
		Timestamps: boolParam(params, "timestamps", true),
		Since:      params["since"],
		Tail:       cmp.Or(params["tail"], "200"),
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	if inspect.Container.Config != nil && inspect.Container.Config.Tty {
		return &logsChannel{Reader: logs, close: logs.Close}, nil
	}
	pr, pw := io.Pipe()
	plugin.Go("docker logs", func() {
		defer func() { _ = pw.CloseWithError(plugin.ErrPanicked) }()
		defer func() { _ = logs.Close() }()
		_, err := stdcopy.StdCopy(pw, pw, logs)
		_ = logs.Close()
		_ = pw.CloseWithError(err)
	})
	return &logsChannel{Reader: pr, close: pr.Close}, nil
}

func (s *Session) openExec(ctx context.Context, params map[string]string) (plugin.Channel, error) {
	id := params["id"]
	if id == "" {
		return nil, fmt.Errorf("%w: container id is required", plugin.ErrInvalidInput)
	}
	cols := uintParam(params, "cols", 80)
	rows := uintParam(params, "rows", 24)
	workdir := strings.TrimSpace(params["workdir"])
	commands := execCommands(params["command"])
	var lastErr error
	for i, cmd := range commands {
		ch, err := s.openExecCommand(ctx, id, cmd, cols, rows, workdir)
		if err == nil {
			return ch, nil
		}
		lastErr = err
		if i >= len(commands)-1 || !termshell.MissingExecutableError(err) {
			break
		}
	}
	return nil, lastErr
}

func (s *Session) openExecCommand(ctx context.Context, id string, cmd []string, cols, rows uint, workdir string) (plugin.Channel, error) {
	marker := newExecMarker()
	opts := execCreateOptions(cmd, cols, rows, workdir)
	opts.Env = []string{execMarkerEnv + "=" + marker}
	created, err := s.cli.ExecCreate(ctx, id, opts)
	if err != nil {
		return nil, DockerErr(err)
	}
	resp, err := s.cli.ExecAttach(ctx, created.ID, dockerclient.ExecAttachOptions{
		TTY:         true,
		ConsoleSize: dockerclient.ConsoleSize{Height: rows, Width: cols},
	})
	if err != nil {
		return nil, DockerErr(err)
	}
	return &execChannel{cli: s.cli, containerID: id, execID: created.ID, marker: marker, resp: resp.HijackedResponse}, nil
}

func execCreateOptions(cmd []string, cols, rows uint, workdir string) dockerclient.ExecCreateOptions {
	return dockerclient.ExecCreateOptions{
		AttachStdin:  true,
		AttachStdout: true,
		AttachStderr: true,
		TTY:          true,
		ConsoleSize:  dockerclient.ConsoleSize{Height: rows, Width: cols},
		WorkingDir:   strings.TrimSpace(workdir),
		Cmd:          cmd,
	}
}

// WhenState gates an action on the row's "state" field.
func WhenState(states ...string) *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: "state", Op: plugin.OpIn, Value: states}}}
}

// StateSeverities colors a container "state" badge by value.
func StateSeverities() map[string]plugin.Severity {
	return map[string]plugin.Severity{
		"running": plugin.SeveritySuccess,
		"paused":  plugin.SeverityWarn, "restarting": plugin.SeverityWarn, "removing": plugin.SeverityWarn,
		"created": plugin.SeverityInfo, "configured": plugin.SeverityInfo,
		"exited": plugin.SeveritySecondary, "stopped": plugin.SeveritySecondary,
		"dead": plugin.SeverityDanger,
	}
}

// ShortImageRef drops the default registry and library namespace, so
// "docker.io/library/nginx:latest" reads "nginx:latest" as the docker CLI shows
// it; other registries stay, a pinned digest is dropped and a bare image ID
// is shortened.
func ShortImageRef(ref string) string {
	if digest, ok := strings.CutPrefix(ref, "sha256:"); ok {
		return shortID(digest)
	}
	ref, _, _ = strings.Cut(ref, "@")
	ref = strings.TrimPrefix(ref, "docker.io/")
	return strings.TrimPrefix(ref, "library/")
}

func ContainerRows(items []container.Summary) []Row {
	rows := make([]Row, 0, len(items))
	for _, c := range items {
		name := firstName(c.Names, shortID(c.ID))
		rows = append(rows, Row{
			"id":             c.ID,
			"name":           name,
			"image":          ShortImageRef(c.Image),
			"imageRef":       c.Image,
			"state":          string(c.State),
			"health":         containerHealth(c),
			"status":         c.Status,
			"createdAt":      unixTime(c.Created),
			"ports":          ports(c.Ports),
			"compose":        c.Labels[ComposeProjectLabel],
			"composeService": c.Labels["com.docker.compose.service"],
			plugin.RowRef:    plugin.ResourceIdentity{Kind: "container", Name: name, UID: c.ID},
		})
	}
	return rows
}

func ImageRows(items []image.Summary) []Row {
	rows := make([]Row, 0, len(items))
	for _, img := range items {
		rows = append(rows, imageRow(img))
	}
	return rows
}

func imageRow(img image.Summary) Row {
	name := firstString(img.RepoTags, firstString(img.RepoDigests, shortID(img.ID)))
	repo, tags := imageRepoTags(img.RepoTags)
	status := imageUsageStatus(img.Containers)
	if repo == "" {
		repo, status = "<none>", imageDanglingStatus(img.Containers)
	}
	return Row{
		"id":          img.ID,
		"shortId":     shortID(img.ID),
		"name":        name,
		"repository":  repo,
		"tags":        tags,
		"status":      status,
		"size":        img.Size,
		"containers":  img.Containers,
		"createdAt":   unixTime(img.Created),
		plugin.RowRef: plugin.ResourceIdentity{Kind: "image", Name: name, UID: img.ID},
	}
}

// imageRepoTags splits an image's references into its first repository and the
// tags listed under it; references to other repositories keep their full name.
func imageRepoTags(refs []string) (string, string) {
	var repo string
	tags := make([]string, 0, len(refs))
	for _, ref := range refs {
		if ref == "<none>:<none>" {
			continue
		}
		r, tag := splitImageRef(ref)
		if repo == "" {
			repo = r
		}
		if r == repo {
			tags = append(tags, tag)
		} else {
			tags = append(tags, ref)
		}
	}
	return repo, strings.Join(tags, ", ")
}

// splitImageRef cuts "registry:5000/app:1.2" into "registry:5000/app" and
// "1.2"; a colon inside the registry host is not a tag separator.
func splitImageRef(ref string) (string, string) {
	i := strings.LastIndex(ref, ":")
	if i < 0 || strings.Contains(ref[i:], "/") {
		return ref, "latest"
	}
	return ref[:i], ref[i+1:]
}

func imageDanglingStatus(containers int64) string {
	if containers > 0 {
		return "In use"
	}
	return "Dangling"
}

func VolumeRows(items []volume.Volume, refCounts volumeRefs, sizes map[string]int64) []Row {
	rows := make([]Row, 0, len(items))
	for _, v := range items {
		rows = append(rows, volumeRowFromVolume(v, refCounts, sizes))
	}
	return rows
}

func NetworkRows(items []network.Summary) []Row {
	rows := make([]Row, 0, len(items))
	for _, n := range items {
		rows = append(rows, Row{
			"id":          n.ID,
			"name":        n.Name,
			"driver":      n.Driver,
			"scope":       n.Scope,
			"internal":    n.Internal,
			"attachable":  n.Attachable,
			"ingress":     n.Ingress,
			"createdAt":   rfc3339(n.Created),
			"compose":     n.Labels[ComposeProjectLabel],
			plugin.RowRef: plugin.ResourceIdentity{Kind: "network", Name: n.Name, UID: n.ID},
		})
	}
	return rows
}

func composeRows(rc *plugin.RequestContext) ([]Row, error) {
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	return composeRowsForSession(rc.Ctx, s)
}

func imageUsageStatus(containers int64) string {
	switch {
	case containers > 0:
		return "In use"
	case containers == 0:
		return "Unused"
	default:
		return "Unknown"
	}
}

func volumeUsageStatus(refs int64) string {
	switch {
	case refs > 0:
		return "In use"
	case refs == 0:
		return "Unused"
	default:
		return "Unknown"
	}
}

// volumeRefs maps a volume name to the containers mounting it.
type volumeRefs map[string][]string

func (r volumeRefs) count(name string) int64 { return int64(len(r[name])) }

// volumeRefCache holds one container-mount index per session: every volume row
// and volume event needs it, so the full container walk is shared.
var volumeRefCache = SessionCache[volumeRefs]{TTL: 5 * time.Second}

// volumeSizeCache holds the `docker system df` volume sizes per session. That
// call walks the whole volume store on disk, so it is refreshed sparingly.
var volumeSizeCache = SessionCache[map[string]int64]{TTL: time.Minute}

func volumeRefCounts(ctx context.Context, s *Session) (volumeRefs, error) {
	return volumeRefCache.Get(s, func() (volumeRefs, error) { return loadVolumeRefs(ctx, s) })
}

func loadVolumeRefs(ctx context.Context, s *Session) (volumeRefs, error) {
	res, err := s.cli.ContainerList(ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, err
	}
	refs := volumeRefs{}
	for _, c := range res.Items {
		seen := map[string]struct{}{}
		for _, m := range c.Mounts {
			if m.Type != mount.TypeVolume || m.Name == "" {
				continue
			}
			if _, dup := seen[m.Name]; dup {
				continue
			}
			seen[m.Name] = struct{}{}
			refs[m.Name] = append(refs[m.Name], firstName(c.Names, shortID(c.ID)))
		}
	}
	for name := range refs {
		sort.Strings(refs[name])
	}
	return refs, nil
}

func volumeSizes(ctx context.Context, s *Session) map[string]int64 {
	sizes, err := volumeSizeCache.Get(s, func() (map[string]int64, error) {
		// Verbose is what carries the per-volume items; without it the daemon still
		// walks the volume store and the response arrives with only totals.
		res, err := s.cli.DiskUsage(ctx, dockerclient.DiskUsageOptions{Volumes: true, Verbose: true})
		if err != nil {
			return nil, err
		}
		sizes := make(map[string]int64, len(res.Volumes.Items))
		for _, v := range res.Volumes.Items {
			if v.UsageData != nil && v.UsageData.Size >= 0 {
				sizes[v.Name] = v.UsageData.Size
			}
		}
		return sizes, nil
	})
	if err != nil {
		return nil
	}
	return sizes
}

func volumeUsage(v volume.Volume, refCounts volumeRefs, sizes map[string]int64) (int64, int64, string) {
	size := int64(-1)
	if v.UsageData != nil {
		size = v.UsageData.Size
	}
	if sz, ok := sizes[v.Name]; ok {
		size = sz
	}
	refs := int64(-1)
	if refCounts != nil {
		refs = refCounts.count(v.Name)
	} else if v.UsageData != nil {
		refs = v.UsageData.RefCount
	}
	return size, refs, volumeUsageStatus(refs)
}

func volumeOverviewRow(v volume.Volume, refCounts volumeRefs, sizes map[string]int64) Row {
	size, refs, status := volumeUsage(v, refCounts, sizes)
	return Row{
		"name":       v.Name,
		"driver":     v.Driver,
		"scope":      v.Scope,
		"mountpoint": v.Mountpoint,
		"createdAt":  v.CreatedAt,
		"labels":     v.Labels,
		"options":    v.Options,
		"size":       size,
		"refs":       refs,
		"usedBy":     strings.Join(refCounts[v.Name], ", "),
		"status":     status,
	}
}

func volumeRowFromVolume(v volume.Volume, refCounts volumeRefs, sizes map[string]int64) Row {
	size, refs, status := volumeUsage(v, refCounts, sizes)
	return Row{
		"id":          v.Name,
		"name":        v.Name,
		"status":      status,
		"driver":      v.Driver,
		"scope":       v.Scope,
		"mountpoint":  v.Mountpoint,
		"size":        size,
		"refs":        refs,
		"usedBy":      strings.Join(refCounts[v.Name], ", "),
		"createdAt":   v.CreatedAt,
		"compose":     v.Labels[ComposeProjectLabel],
		plugin.RowRef: plugin.ResourceIdentity{Kind: "volume", Name: v.Name, UID: v.Name},
	}
}

// Compose project states, derived from how many of its containers run.
const (
	ComposeEmpty   = "Empty"
	ComposeRunning = "Running"
	ComposeStopped = "Stopped"
	ComposePartial = "Partial"
)

func composeStatus(running, total int) string {
	switch {
	case total == 0:
		return ComposeEmpty
	case running == total:
		return ComposeRunning
	case running == 0:
		return ComposeStopped
	default:
		return ComposePartial
	}
}

// WhenProject gates an action on a Compose project row's "status" field.
func WhenProject(states ...string) *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{{Field: "status", Op: plugin.OpIn, Value: states}}}
}

func containersForCompose(rc *plugin.RequestContext, project string) ([]Row, error) {
	if project == "" {
		return nil, fmt.Errorf("%w: compose project is required", plugin.ErrInvalidInput)
	}
	s, err := sess(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.cli.ContainerList(rc.Ctx, dockerclient.ContainerListOptions{All: true})
	if err != nil {
		return nil, DockerErr(err)
	}
	filtered := make([]container.Summary, 0, len(res.Items))
	for _, c := range res.Items {
		if c.Labels[ComposeProjectLabel] == project {
			filtered = append(filtered, c)
		}
	}
	return ContainerRows(filtered), nil
}

// PageRows serves an engine list: name order unless the grid sorts.
func PageRows(rc *plugin.RequestContext, rows []Row) (plugin.Page[Row], error) {
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "name"})
}

func resourceEventFromDocker(msg events.Message) *plugin.ResourceEvent {
	id := msg.Actor.ID
	if id == "" {
		return nil
	}
	evType, state, ok := containerEventKind(msg.Action)
	if !ok {
		return nil
	}
	name := msg.Actor.Attributes["name"]
	if name == "" {
		name = shortID(id)
	}
	ref := plugin.ResourceIdentity{Kind: "container", Name: name, UID: id}
	resource := Row{
		"id":          id,
		"name":        name,
		"status":      string(msg.Action),
		plugin.RowRef: ref,
	}
	// Patch state only for transitions with a known state, so a merge never
	// clobbers the live state with an empty or non-state action label.
	if state != "" {
		resource["state"] = state
	}
	return &plugin.ResourceEvent{Type: evType, Ref: ref, Resource: resource}
}

// containerEventKind maps a Docker lifecycle event to a list patch. Only destroy
// removes a row; a container that merely exits (die/stop/kill) stays listed as
// "exited". Non-lifecycle noise (exec_*, attach, top, resize, …) is dropped.
func containerEventKind(action events.Action) (evType, state string, ok bool) {
	switch action {
	case events.ActionCreate:
		return "added", "created", true
	case events.ActionDestroy:
		return "deleted", "", true
	case events.ActionStart, events.ActionUnPause, events.ActionRestart:
		return "updated", "running", true
	case events.ActionDie, events.ActionStop, events.ActionKill, events.ActionOOM:
		return "updated", "exited", true
	case events.ActionPause:
		return "updated", "paused", true
	case events.ActionRename, events.ActionUpdate:
		return "updated", "", true
	default:
		return "", "", false
	}
}

func streamParams(rc *plugin.RequestContext) map[string]string {
	params := map[string]string{"id": rc.Param("id")}
	for _, key := range []string{"cols", "rows", "command", "tail", "since", "follow", "timestamps", "stream"} {
		if v := rc.Param(key); v != "" {
			params[key] = v
		} else if v := rc.Query().Get(key); v != "" {
			params[key] = v
		}
	}
	for key, vals := range rc.Query() {
		if strings.HasPrefix(key, "p.") || len(vals) == 0 {
			continue
		}
		if _, ok := params[key]; !ok {
			params[key] = vals[0]
		}
	}
	return params
}

func CreateContainerSchema() *plugin.Schema {
	onFailure := plugin.Condition{AllOf: []plugin.Rule{{Field: "restart", Op: plugin.OpEq, Value: string(container.RestartPolicyOnFailure)}}}
	return &plugin.Schema{Groups: []plugin.Group{
		{Name: "Container", Fields: []plugin.Field{
			{Key: "name", Label: "Name", Type: plugin.FieldText, Placeholder: "web", Validators: nameValidators()},
			{Key: "image", Label: "Image", Type: plugin.FieldAutocomplete, Required: true, Placeholder: "nginx:latest"},
			{Key: "pull", Label: "Pull image first", Type: plugin.FieldToggle, Default: true},
			{Key: "start", Label: "Start after create", Type: plugin.FieldToggle, Default: true},
		}},
		{Name: "Runtime", Fields: []plugin.Field{
			{Key: "command", Label: "Command", Type: plugin.FieldText, Placeholder: "sleep 3600"},
			{Key: "entrypoint", Label: "Entrypoint", Type: plugin.FieldText, Placeholder: "/bin/sh"},
			{Key: "user", Label: "User", Type: plugin.FieldText, Placeholder: "1000:1000"},
			{Key: "working_dir", Label: "Working directory", Type: plugin.FieldText, Placeholder: "/app"},
			{Key: "env", Label: "Environment", Type: plugin.FieldTextarea, Placeholder: "APP_ENV=prod\nLOG_LEVEL=info"},
			{Key: "tty", Label: "TTY", Type: plugin.FieldToggle},
			{Key: "open_stdin", Label: "Open stdin", Type: plugin.FieldToggle},
		}},
		{Name: "Host", Fields: []plugin.Field{
			{Key: "ports", Label: "Published ports", Type: plugin.FieldTextarea, Placeholder: "8080:80/tcp\n127.0.0.1:5432:5432/tcp"},
			{Key: "binds", Label: "Bind mounts", Type: plugin.FieldTextarea, Placeholder: "/srv/app:/app:ro\n/var/log/app:/logs"},
			{Key: "network", Label: "Network", Type: plugin.FieldAutocomplete, Placeholder: "bridge", Options: containerNetworkOptions()},
			{Key: "restart", Label: "Restart policy", Type: plugin.FieldSelect, Default: string(container.RestartPolicyDisabled), Options: []plugin.Option{
				{Label: "No", Value: string(container.RestartPolicyDisabled)},
				{Label: "Always", Value: string(container.RestartPolicyAlways)},
				{Label: "Unless stopped", Value: string(container.RestartPolicyUnlessStopped)},
				{Label: "On failure", Value: string(container.RestartPolicyOnFailure)},
			}},
			{Key: "restart_retries", Label: "Restart retries", Type: plugin.FieldNumber, VisibleWhen: &onFailure, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 0}}},
		}},
	}}
}

func containerNetworkOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "Bridge", Value: "bridge"},
		{Label: "Host", Value: "host"},
		{Label: "None", Value: "none"},
	}
}

func LogsSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Logs", Fields: []plugin.Field{
		{Key: "tail", Label: "Tail", Type: plugin.FieldText, Default: "200", Placeholder: "200 or all", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^(all|10000|[0-9]{1,4})$`, Message: "Tail is a line count up to 10000, or all"}}},
		{Key: "since", Label: "Since", Type: plugin.FieldText, Placeholder: "10m, 2026-06-13T12:00:00Z", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[0-9A-Za-z:.+-]{0,40}$`, Message: "Since is a duration such as 15m or an RFC 3339 time"}}},
		{Key: "follow", Label: "Follow", Type: plugin.FieldToggle, Default: true},
		{Key: "timestamps", Label: "Timestamps", Type: plugin.FieldToggle, Default: true},
		{Key: "stream", Label: "Output", Type: plugin.FieldSelect, Default: logStreamAll, Options: logStreamOptions},
	}}}}
}

const (
	logStreamAll    = "all"
	logStreamStdout = "stdout"
	logStreamStderr = "stderr"
)

var logStreamOptions = []plugin.Option{
	{Label: "stdout and stderr", Value: logStreamAll},
	{Label: "stdout only", Value: logStreamStdout},
	{Label: "stderr only", Value: logStreamStderr},
}

// logStreams picks the output streams a log shows. A TTY container writes
// everything to stdout, so "stderr only" shows nothing there.
func logStreams(stream string) (stdout, stderr bool) {
	switch stream {
	case logStreamStdout:
		return true, false
	case logStreamStderr:
		return false, true
	default:
		return true, true
	}
}

func ExecSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Exec", Fields: []plugin.Field{
		{Key: "cols", Label: "Columns", Type: plugin.FieldNumber, Default: 80, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 20}, {Type: plugin.ValidatorMax, Value: 300}}},
		{Key: "rows", Label: "Rows", Type: plugin.FieldNumber, Default: 24, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 5}, {Type: plugin.ValidatorMax, Value: 120}}},
		{Key: "command", Label: "Command", Type: plugin.FieldText, Placeholder: "/bin/sh"},
	}}}}
}

// DockerErr maps a moby client error to a platform sentinel so the response
// layer can pick the right status code.
func DockerErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case cerrdefs.IsNotFound(err):
		return fmt.Errorf("%w: %w", plugin.ErrNotFound, err)
	case cerrdefs.IsInvalidArgument(err):
		return fmt.Errorf("%w: %w", plugin.ErrInvalidInput, err)
	case cerrdefs.IsConflict(err):
		return fmt.Errorf("%w: %w", plugin.ErrConflict, err)
	case cerrdefs.IsUnavailable(err):
		return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	default:
		return err
	}
}

// RawOrValue returns the daemon's raw inspect JSON when present, falling back to
// the typed value. Plugin packages use it for their own inspect routes.
func RawOrValue(raw json.RawMessage, value any) (any, error) {
	return rawOrValue(raw, value)
}

func rawOrValue(raw json.RawMessage, value any) (any, error) {
	if len(raw) == 0 {
		return value, nil
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return value, nil
	}
	return out, nil
}

func pickStruct(value any, keys ...string) Row {
	var m map[string]any
	b, err := json.Marshal(value)
	if err != nil || json.Unmarshal(b, &m) != nil {
		return Row{}
	}
	out := Row{}
	for _, key := range keys {
		if v, ok := m[key]; ok {
			out[key] = v
		}
	}
	return out
}

func mapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func firstName(names []string, fallback string) string {
	if len(names) == 0 {
		return fallback
	}
	return strings.TrimPrefix(names[0], "/")
}

func firstString(values []string, fallback string) string {
	if len(values) == 0 || values[0] == "" || values[0] == "<none>:<none>" {
		return fallback
	}
	return values[0]
}

func boolDefault(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func shellFields(field string, value string) ([]string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, nil
	}
	parts, err := shellquote.Split(value)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid %s: %w", plugin.ErrInvalidInput, field, err)
	}
	return parts, nil
}

func nonEmptyLines(value string) []string {
	lines := strings.Split(value, "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out = append(out, line)
	}
	return out
}

func parseEnvLines(value string) ([]string, error) {
	lines := nonEmptyLines(value)
	for _, line := range lines {
		key, _, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("%w: environment entries must be KEY=value", plugin.ErrInvalidInput)
		}
	}
	return lines, nil
}

func parseRestartPolicy(value string, retries int) (container.RestartPolicy, error) {
	switch container.RestartPolicyMode(strings.TrimSpace(value)) {
	case "", container.RestartPolicyDisabled:
		return container.RestartPolicy{Name: container.RestartPolicyDisabled}, nil
	case container.RestartPolicyAlways:
		return container.RestartPolicy{Name: container.RestartPolicyAlways}, nil
	case container.RestartPolicyUnlessStopped:
		return container.RestartPolicy{Name: container.RestartPolicyUnlessStopped}, nil
	case container.RestartPolicyOnFailure:
		if retries < 0 {
			return container.RestartPolicy{}, fmt.Errorf("%w: restart retries cannot be negative", plugin.ErrInvalidInput)
		}
		return container.RestartPolicy{Name: container.RestartPolicyOnFailure, MaximumRetryCount: retries}, nil
	default:
		return container.RestartPolicy{}, fmt.Errorf("%w: unsupported restart policy %q", plugin.ErrInvalidInput, value)
	}
}

func parsePublishedPorts(value string) (network.PortSet, network.PortMap, error) {
	lines := nonEmptyLines(value)
	if len(lines) == 0 {
		return nil, nil, nil
	}
	exposed := network.PortSet{}
	bindings := network.PortMap{}
	for _, line := range lines {
		hostIP, hostPort, containerPort, err := splitPublishedPort(line)
		if err != nil {
			return nil, nil, err
		}
		port, err := network.ParsePort(containerPort)
		if err != nil {
			return nil, nil, fmt.Errorf("%w: invalid container port %q", plugin.ErrInvalidInput, containerPort)
		}
		binding := network.PortBinding{HostPort: hostPort}
		if hostIP != "" {
			ip, err := netip.ParseAddr(hostIP)
			if err != nil {
				return nil, nil, fmt.Errorf("%w: invalid host IP %q", plugin.ErrInvalidInput, hostIP)
			}
			binding.HostIP = ip
		}
		exposed[port] = struct{}{}
		bindings[port] = append(bindings[port], binding)
	}
	return exposed, bindings, nil
}

func splitPublishedPort(value string) (hostIP string, hostPort string, containerPort string, err error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", "", fmt.Errorf("%w: port entry is empty", plugin.ErrInvalidInput)
	}
	if strings.HasPrefix(value, "[") {
		end := strings.Index(value, "]")
		if end < 0 || len(value) <= end+2 || value[end+1] != ':' {
			return "", "", "", fmt.Errorf("%w: invalid published port %q", plugin.ErrInvalidInput, value)
		}
		hostIP = value[1:end]
		rest := strings.Split(value[end+2:], ":")
		if len(rest) != 2 {
			return "", "", "", fmt.Errorf("%w: invalid published port %q", plugin.ErrInvalidInput, value)
		}
		return hostIP, rest[0], rest[1], nil
	}
	parts := strings.Split(value, ":")
	switch len(parts) {
	case 1:
		return "", "", parts[0], nil
	case 2:
		return "", parts[0], parts[1], nil
	case 3:
		return parts[0], parts[1], parts[2], nil
	default:
		return "", "", "", fmt.Errorf("%w: invalid published port %q", plugin.ErrInvalidInput, value)
	}
}

// ShortID trims a sha256 prefix and truncates to 12 chars for display.
func ShortID(id string) string { return shortID(id) }

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func unixTime(sec int64) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(sec, 0).UTC().Format(time.RFC3339)
}

// ports renders published ports the way `docker ps` does, but folds the IPv4
// and IPv6 bindings of one mapping into a single entry and drops wildcard host
// addresses, so a typical web container reads "8080->80/tcp".
func ports(ports []container.PortSummary) string {
	out := make([]string, 0, len(ports))
	seen := map[string]struct{}{}
	for _, p := range ports {
		target := strconv.Itoa(int(p.PrivatePort)) + "/" + p.Type
		if p.PublicPort > 0 {
			host := strconv.Itoa(int(p.PublicPort))
			if ip := p.IP.String(); p.IP.IsValid() && !p.IP.IsUnspecified() {
				host = ip + ":" + host
			}
			target = host + "->" + target
		}
		if _, dup := seen[target]; dup {
			continue
		}
		seen[target] = struct{}{}
		out = append(out, target)
	}
	return strings.Join(out, ", ")
}

// containerHealth reads the healthcheck status from the list summary: newer
// daemons report it as a field, older ones (and Podman's compat API) only in
// the status text, e.g. "Up 3 minutes (healthy)".
func containerHealth(c container.Summary) string {
	if c.Health != nil && c.Health.Status != "" && c.Health.Status != container.NoHealthcheck {
		return string(c.Health.Status)
	}
	switch {
	case strings.Contains(c.Status, "(unhealthy)"):
		return "unhealthy"
	case strings.Contains(c.Status, "(healthy)"):
		return "healthy"
	case strings.Contains(c.Status, "(health: starting)"):
		return "starting"
	}
	return ""
}

func portMap(ports network.PortMap) string {
	out := make([]string, 0, len(ports))
	for p, bindings := range ports {
		target := p.String()
		if len(bindings) == 0 {
			out = append(out, target)
			continue
		}
		for _, b := range bindings {
			host := b.HostPort
			if b.HostIP.IsValid() {
				host = b.HostIP.String() + ":" + host
			}
			out = append(out, host+"->"+target)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func boolParam(params map[string]string, key string, fallback bool) bool {
	raw := params[key]
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return fallback
	}
	return v
}

func uintParam(params map[string]string, key string, fallback uint) uint {
	raw := params[key]
	if raw == "" {
		return fallback
	}
	n, err := strconv.ParseUint(raw, 10, 32)
	if err != nil || n == 0 {
		return fallback
	}
	return uint(n)
}

func execCommand(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return []string{"/bin/sh", "-c", termshell.Launch}
	}
	return []string{"/bin/sh", "-lc", raw}
}

func execCommands(raw string) [][]string {
	if strings.TrimSpace(raw) != "" {
		return [][]string{execCommand(raw)}
	}
	return termshell.Commands("", true)
}

func ptr[T any](v T) *T {
	return &v
}
