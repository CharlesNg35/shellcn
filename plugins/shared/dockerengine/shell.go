package dockerengine

import (
	"context"
	"fmt"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/plugins/shared/termshell"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	engineShellHome      = "/root"
	engineShellKeepalive = "trap : TERM INT; sleep 2147483647 & wait"
)

// ShellCLI is the engine's own CLI, run in a helper container that reaches the
// daemon through its socket (or its TCP address): the engine shell.
type ShellCLI struct {
	Image string
	// Name is the helper container's name; Label marks it as ShellCN's.
	Name  string
	Label string
	// HostEnv is the variable the CLI reads the daemon address from, and
	// Socket where the daemon socket is mounted for it.
	HostEnv string
	Socket  string
}

// DockerCLI is the Docker CLI image talking to the daemon socket.
var DockerCLI = ShellCLI{
	Image:   "docker.io/library/docker:28-cli",
	Name:    "shellcn-docker-shell",
	Label:   "shellcn.io/docker-shell",
	HostEnv: "DOCKER_HOST",
	Socket:  "/var/run/docker.sock",
}

// PodmanCLI is Podman in remote mode: CONTAINER_HOST makes every podman
// command a client of the connection's service rather than a nested engine.
var PodmanCLI = ShellCLI{
	Image:   "quay.io/podman/stable:v6",
	Name:    "shellcn-podman-shell",
	Label:   "shellcn.io/podman-shell",
	HostEnv: "CONTAINER_HOST",
	Socket:  "/run/podman/podman.sock",
}

// stream opens the engine shell: an exec into the helper container, created
// and started on first use.
func (c ShellCLI) stream(rc *plugin.RequestContext, client plugin.ClientStream) error {
	s, err := sess(rc)
	if err != nil {
		return err
	}
	id, err := s.ensureEngineShellContainer(client.Context(), c)
	if err != nil {
		termshell.WriteExecError(client, err)
		return err
	}

	params := streamParams(rc)
	params["id"] = id
	params["workdir"] = engineShellHome
	ch, err := s.openExec(client.Context(), params)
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

func (s *Session) ensureEngineShellContainer(ctx context.Context, c ShellCLI) (string, error) {
	inspect, err := s.cli.ContainerInspect(ctx, c.Name, dockerclient.ContainerInspectOptions{})
	if err == nil {
		if inspect.Container.State != nil && inspect.Container.State.Running {
			return inspect.Container.ID, nil
		}
		if inspect.Container.State != nil && inspect.Container.State.Dead {
			_, _ = s.cli.ContainerRemove(ctx, inspect.Container.ID, dockerclient.ContainerRemoveOptions{Force: true, RemoveVolumes: true})
			return s.createEngineShellContainer(ctx, c)
		}
		if _, err := s.cli.ContainerStart(ctx, inspect.Container.ID, dockerclient.ContainerStartOptions{}); err != nil {
			return "", DockerErr(err)
		}
		return inspect.Container.ID, nil
	}
	if !cerrdefs.IsNotFound(err) {
		return "", DockerErr(err)
	}
	return s.createEngineShellContainer(ctx, c)
}

func (s *Session) createEngineShellContainer(ctx context.Context, c ShellCLI) (string, error) {
	if err := s.ensureHelperImage(ctx, c.Image, "the engine shell"); err != nil {
		return "", err
	}
	created, err := s.cli.ContainerCreate(ctx, c.createOptions(s.endpoint))
	if err != nil {
		return "", DockerErr(err)
	}
	if _, err := s.cli.ContainerStart(ctx, created.ID, dockerclient.ContainerStartOptions{}); err != nil {
		return "", DockerErr(err)
	}
	return created.ID, nil
}

func (s *Session) pullImage(ctx context.Context, ref string) error {
	pull, err := s.cli.ImagePull(ctx, ref, dockerclient.ImagePullOptions{})
	if err != nil {
		return DockerErr(err)
	}
	if err := pull.Wait(ctx); err != nil {
		_ = pull.Close()
		return DockerErr(err)
	}
	if err := pull.Close(); err != nil {
		return DockerErr(err)
	}
	return nil
}

func (c ShellCLI) createOptions(ep endpoint) dockerclient.ContainerCreateOptions {
	env := []string{fmt.Sprintf("%s=unix://%s", c.HostEnv, c.Socket)}
	binds := []string{fmt.Sprintf("%s:%s:rw", c.Socket, c.Socket)}
	if ep.network == "unix" && ep.address != "" {
		binds = []string{fmt.Sprintf("%s:%s:rw", ep.address, c.Socket)}
	}
	if ep.network == "tcp" && ep.address != "" {
		env = []string{fmt.Sprintf("%s=tcp://%s", c.HostEnv, ep.address)}
		binds = nil
	}
	return dockerclient.ContainerCreateOptions{
		Name: c.Name,
		Config: &container.Config{
			Image:      c.Image,
			Cmd:        []string{"/bin/sh", "-c", engineShellKeepalive},
			Env:        append(env, "HOME="+engineShellHome),
			OpenStdin:  true,
			Tty:        true,
			WorkingDir: engineShellHome,
			Labels:     c.labels(),
			StopSignal: "SIGTERM",
		},
		HostConfig: &container.HostConfig{
			Binds:         binds,
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
		},
	}
}

func (c ShellCLI) labels() map[string]string {
	return map[string]string{
		"app.kubernetes.io/managed-by": "shellcn",
		c.Label:                        "true",
	}
}
