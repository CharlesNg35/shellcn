package dockerengine

import (
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// DockerStartStates and DockerStopStates gate lifecycle actions on Docker's
// container states; Podman adds its own configured/stopped states.
var (
	DockerStartStates = []string{"created", "exited", "dead"}
	DockerStopStates  = []string{"running", "paused", "restarting"}
)

func (e Engine) startStates() []string {
	if len(e.StartStates) > 0 {
		return e.StartStates
	}
	return DockerStartStates
}

func (e Engine) stopStates() []string {
	if len(e.StopStates) > 0 {
		return e.StopStates
	}
	return DockerStopStates
}

func removed() *plugin.ActionSuccess {
	return &plugin.ActionSuccess{Navigate: plugin.NavigateList}
}

func (e Engine) Actions() []plugin.Action {
	p := uidParams
	out := []plugin.Action{
		{ID: e.id("container.create"), Label: "New container", Icon: plugin.Lucide("plus"), RouteID: e.id("container.create")},
		{ID: e.id("container.open"), Label: "Open port", Icon: plugin.Lucide("external-link"), RouteID: e.id("container.open"), Open: plugin.OpenURL, Params: p(), EnabledWhen: WhenState("running")},
		{ID: e.id("container.start"), Bulk: true, Noun: noun("container", "containers"), Label: "Start", Icon: plugin.Lucide("play"), RouteID: e.id("container.start"), Params: p(), EnabledWhen: WhenState(e.startStates()...), Group: "Lifecycle"},
		{ID: e.id("container.stop"), Bulk: true, Noun: noun("container", "containers"), Label: "Stop", Icon: plugin.Lucide("square"), RouteID: e.id("container.stop"), Params: p(), Confirm: true, EnabledWhen: WhenState(e.stopStates()...), Group: "Lifecycle"},
		{ID: e.id("container.restart"), Bulk: true, Noun: noun("container", "containers"), Label: "Restart", Icon: plugin.Lucide("refresh-cw"), RouteID: e.id("container.restart"), Params: p(), Confirm: true, EnabledWhen: WhenState("running", "paused"), Group: "Lifecycle"},
		{ID: e.id("container.pause"), Label: "Pause", Icon: plugin.Lucide("pause"), RouteID: e.id("container.pause"), Params: p(), EnabledWhen: WhenState("running"), Group: "Lifecycle"},
		{ID: e.id("container.unpause"), Label: "Unpause", Icon: plugin.Lucide("play"), RouteID: e.id("container.unpause"), Params: p(), EnabledWhen: WhenState("paused"), Group: "Lifecycle"},
		{ID: e.id("container.kill"), Bulk: true, Noun: noun("container", "containers"), Label: "Kill", Icon: plugin.Lucide("skull"), RouteID: e.id("container.kill"), Params: p(), Confirm: true, ConfirmText: "The process is killed without a chance to clean up.", EnabledWhen: WhenState(e.stopStates()...), Group: "Lifecycle"},
		{ID: e.id("container.rename"), Label: "Rename", Icon: plugin.Lucide("pencil"), RouteID: e.id("container.rename"), Params: p()},
		{ID: e.id("container.commit"), Label: "Commit image", Icon: plugin.Lucide("package-plus"), RouteID: e.id("container.commit"), Params: p(), Group: "Image"},
		{ID: e.id("container.redeploy"), Label: "Redeploy", Icon: plugin.Lucide("refresh-cw"), RouteID: e.id("container.redeploy"), Params: p(), Confirm: true, ConfirmText: "Recreate this container from its current configuration? The existing container will be removed first.", Group: "Lifecycle"},
		{ID: e.id("container.remove"), Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: e.id("container.remove"), Params: p(), Confirm: true, ConfirmText: "Anonymous volumes are removed too; named volumes are not.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true, Noun: noun("container", "containers"), Verb: "Force remove"},
		{ID: e.id("image.pull"), Label: "Pull image", Icon: plugin.Lucide("download"), RouteID: e.id("image.pull"), Open: plugin.OpenDock, Panel: plugin.PanelTaskProgress, Config: plugin.TaskProgressConfig{Title: "Image pull"}, PromptInput: true},
		{ID: e.id("image.build"), Label: "Build image", Icon: plugin.Lucide("hammer"), RouteID: e.id("image.build")},
		{ID: e.id("image.tag"), Label: "Tag", Icon: plugin.Lucide("tag"), RouteID: e.id("image.tag"), Params: p()},
		{ID: e.id("image.push"), Label: "Push", Icon: plugin.Lucide("upload"), RouteID: e.id("image.push"), Params: p()},
		{ID: e.id("registry.check"), Label: "Check login", Icon: plugin.Lucide("key-round"), RouteID: e.id("registry.check"), Params: map[string]string{"id": "${record.registry}"}, Target: "${record.registry}", SuccessText: "Login for ${record.registry} works", OnSuccess: &plugin.ActionSuccess{Effects: []plugin.ActionEffect{{Type: plugin.ActionEffectDismissFailedTasks, DismissFailedTasks: &plugin.DismissFailedTasksEffect{Action: e.id("image.pull")}}}}},
		{ID: e.id("image.remove"), Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: e.id("image.remove"), Params: p(), Confirm: true, ConfirmText: "Untagged child layers are pruned.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true, Noun: noun("image", "images"), Verb: "Force remove"},
		{ID: e.id("volume.create"), Label: "Create volume", Icon: plugin.Lucide("plus"), RouteID: e.id("volume.create")},
		{ID: e.id("volume.backup"), Label: "Backup", Icon: plugin.Lucide("archive"), RouteID: e.id("volume.backup.url"), Open: plugin.OpenURL, Params: p(), Confirm: true, ConfirmText: "Download this volume as a tar archive through a temporary helper container?"},
		{ID: e.id("volume.remove"), Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: e.id("volume.remove"), Params: p(), Confirm: true, ConfirmText: "Volume data is permanently deleted.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true, Noun: noun("volume", "volumes")},
		{ID: e.id("network.create"), Label: "Create network", Icon: plugin.Lucide("plus"), RouteID: e.id("network.create")},
		{ID: e.id("network.connect"), Label: "Connect container", Icon: plugin.Lucide("link"), RouteID: e.id("network.connect"), Params: p()},
		{ID: e.id("network.disconnect"), Label: "Disconnect container", Icon: plugin.Lucide("unlink"), RouteID: e.id("network.disconnect"), Params: p()},
		{ID: e.id("network.remove"), Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: e.id("network.remove"), Params: p(), Confirm: true, Target: "${resource.name}", OnSuccess: removed(), Bulk: true, Noun: noun("network", "networks")},
		{ID: e.id("compose.up"), Label: "Start project", Icon: plugin.Lucide("play"), RouteID: e.id("compose.up"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Start every stopped container in this Compose project?", VisibleWhen: WhenProject(ComposeStopped, ComposePartial)},
		{ID: e.id("compose.stop"), Label: "Stop project", Icon: plugin.Lucide("square"), RouteID: e.id("compose.stop"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Stop every running container in this Compose project? They are kept and can be started again.", VisibleWhen: WhenProject(ComposeRunning, ComposePartial)},
		{ID: e.id("compose.restart"), Label: "Restart project", Icon: plugin.Lucide("refresh-cw"), RouteID: e.id("compose.restart"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Restart every container in this Compose project?", VisibleWhen: WhenProject(ComposeRunning, ComposePartial)},
		{ID: e.id("compose.down"), Label: "Remove project containers", Icon: plugin.Lucide("trash"), RouteID: e.id("compose.down"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Anonymous volumes are removed too; named volumes remain.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true, Noun: noun("project", "projects"), Verb: "Stop and force remove the containers of", SuccessText: "Containers of ${resource.name} removed"},
		e.prune("containers", "", "Prune stopped", "Remove", noun("container", "containers"), nil, "Their writable layers and logs are deleted.", "Nothing to prune: every container is running."),
		e.prune("images", "", "Prune dangling", "Remove", noun("image", "images"), nil, "Untagged layers are deleted; tagged images stay.", "No dangling images."),
		e.prune("images", ".unused", "Prune unused", "Remove", noun("image", "images"), map[string]string{"all": "true"}, "Every image no container uses is deleted, tagged ones included.", "Every image is used by a container."),
		e.prune("volumes", "", "Prune unused", "Delete", noun("volume", "volumes"), nil, "Their data is permanently deleted, named volumes included.", "Every volume is mounted by a container."),
		e.prune("networks", "", "Prune unused", "Remove", noun("network", "networks"), nil, "", "No unused custom networks."),
	}
	if e.EngineShell {
		out = append(out, plugin.Action{ID: e.id("engine.shell"), Label: e.Title + " shell", Icon: plugin.Lucide("terminal"), RouteID: e.id("engine.shell"), Open: plugin.OpenDock, Panel: plugin.PanelTerminal, Params: map[string]string{"cols": "80", "rows": "24"}, Config: plugin.TerminalConfig{Zoom: true, Search: true, Shell: plugin.TerminalShellPOSIX}, Confirm: true, ConfirmText: "Open a " + e.Title + " shell with access to the " + e.Title + " daemon?"})
	}
	return append(out, e.ExtraActions...)
}

// prune runs a kind's prune behind a confirm that lists exactly what it
// removes and how much space that frees.
func (e Engine) prune(kind, variant, label, verb string, n *plugin.Noun, params map[string]string, consequence, empty string) plugin.Action {
	return plugin.Action{
		ID: e.id(kind + ".prune" + variant), Label: label, Icon: plugin.Lucide("eraser"), RouteID: e.id(kind + ".prune"), Params: params,
		Confirm: true, ConfirmText: consequence, Noun: n, Verb: verb,
		Preview: &plugin.ActionPreview{
			Source:      plugin.DataSource{RouteID: e.id(kind + ".prunable"), Params: params},
			DetailField: "detail", SizeField: "size", EmptyText: empty, Done: strings.ToLower(verb) + "d",
		},
	}
}

func noun(one, other string) *plugin.Noun { return &plugin.Noun{One: one, Other: other} }
