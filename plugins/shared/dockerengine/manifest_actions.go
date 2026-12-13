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
		{ID: e.id("container.create"), Label: "New container", Icon: icon("plus"), RouteID: e.id("container.create")},
		{ID: e.id("container.open"), Label: "Open port", Icon: icon("external-link"), RouteID: e.id("container.open"), Open: plugin.OpenURL, Params: p(), EnabledWhen: WhenState("running")},
		{ID: e.id("container.start"), Bulk: true, Label: "Start", Icon: icon("play"), RouteID: e.id("container.start"), Params: p(), EnabledWhen: WhenState(e.startStates()...), Group: "Lifecycle"},
		{ID: e.id("container.stop"), Bulk: true, Label: "Stop", Icon: icon("square"), RouteID: e.id("container.stop"), Params: p(), Confirm: true, ConfirmText: "Stop this container?", EnabledWhen: WhenState(e.stopStates()...), Group: "Lifecycle"},
		{ID: e.id("container.restart"), Bulk: true, Label: "Restart", Icon: icon("refresh-cw"), RouteID: e.id("container.restart"), Params: p(), Confirm: true, ConfirmText: "Restart this container?", EnabledWhen: WhenState("running", "paused"), Group: "Lifecycle"},
		{ID: e.id("container.pause"), Label: "Pause", Icon: icon("pause"), RouteID: e.id("container.pause"), Params: p(), EnabledWhen: WhenState("running"), Group: "Lifecycle"},
		{ID: e.id("container.unpause"), Label: "Unpause", Icon: icon("play"), RouteID: e.id("container.unpause"), Params: p(), EnabledWhen: WhenState("paused"), Group: "Lifecycle"},
		{ID: e.id("container.kill"), Bulk: true, Label: "Kill", Icon: icon("skull"), RouteID: e.id("container.kill"), Params: p(), Confirm: true, ConfirmText: "Send a kill signal to this container?", EnabledWhen: WhenState(e.stopStates()...), Group: "Lifecycle"},
		{ID: e.id("container.rename"), Label: "Rename", Icon: icon("pencil"), RouteID: e.id("container.rename"), Params: p()},
		{ID: e.id("container.commit"), Label: "Commit image", Icon: icon("package-plus"), RouteID: e.id("container.commit"), Params: p(), Group: "Image"},
		{ID: e.id("container.redeploy"), Label: "Redeploy", Icon: icon("refresh-cw"), RouteID: e.id("container.redeploy"), Params: p(), Confirm: true, ConfirmText: "Recreate this container from its current configuration? The existing container will be removed first.", Group: "Lifecycle"},
		{ID: e.id("container.remove"), Label: "Remove", Icon: icon("trash"), RouteID: e.id("container.remove"), Params: p(), Confirm: true, ConfirmText: "Force remove this container and its anonymous volumes? Named volumes are not removed.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true},
		{ID: e.id("image.pull"), Label: "Pull image", Icon: icon("download"), RouteID: e.id("image.pull"), Open: plugin.OpenDock, Panel: plugin.PanelTaskProgress, Config: plugin.TaskProgressConfig{Title: "Image pull"}, PromptInput: true},
		{ID: e.id("image.build"), Label: "Build image", Icon: icon("hammer"), RouteID: e.id("image.build")},
		{ID: e.id("image.tag"), Label: "Tag", Icon: icon("tag"), RouteID: e.id("image.tag"), Params: p()},
		{ID: e.id("image.push"), Label: "Push", Icon: icon("upload"), RouteID: e.id("image.push"), Params: p()},
		{ID: e.id("image.remove"), Label: "Remove", Icon: icon("trash"), RouteID: e.id("image.remove"), Params: p(), Confirm: true, ConfirmText: "Force remove this image tag or image ID and prune untagged child layers?", Target: "${resource.name}", OnSuccess: removed(), Bulk: true},
		{ID: e.id("volume.create"), Label: "Create volume", Icon: icon("plus"), RouteID: e.id("volume.create")},
		{ID: e.id("volume.backup"), Label: "Backup", Icon: icon("archive"), RouteID: e.id("volume.backup.url"), Open: plugin.OpenURL, Params: p(), Confirm: true, ConfirmText: "Download this volume as a tar archive through a temporary helper container?"},
		{ID: e.id("volume.remove"), Label: "Remove", Icon: icon("trash"), RouteID: e.id("volume.remove"), Params: p(), Confirm: true, ConfirmText: "Remove this volume and permanently delete its data?", Target: "${resource.name}", OnSuccess: removed(), Bulk: true},
		{ID: e.id("network.create"), Label: "Create network", Icon: icon("plus"), RouteID: e.id("network.create")},
		{ID: e.id("network.connect"), Label: "Connect container", Icon: icon("link"), RouteID: e.id("network.connect"), Params: p()},
		{ID: e.id("network.disconnect"), Label: "Disconnect container", Icon: icon("unlink"), RouteID: e.id("network.disconnect"), Params: p()},
		{ID: e.id("network.remove"), Label: "Remove", Icon: icon("trash"), RouteID: e.id("network.remove"), Params: p(), Confirm: true, ConfirmText: "Remove this network?", Target: "${resource.name}", OnSuccess: removed(), Bulk: true},
		{ID: e.id("compose.up"), Label: "Start project", Icon: icon("play"), RouteID: e.id("compose.up"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Start every existing container in this Compose project?"},
		{ID: e.id("compose.down"), Label: "Remove project containers", Icon: icon("trash"), RouteID: e.id("compose.down"), Params: map[string]string{"project": "${resource.uid}"}, Confirm: true, ConfirmText: "Stop and force remove all containers in this Compose project, including their anonymous volumes? Named volumes remain.", Target: "${resource.name}", OnSuccess: removed(), Bulk: true},
		e.prunePreview("containers", "Prune stopped", nil, "Nothing to prune: every container is running."),
		e.prunePreview("images", "Prune dangling", nil, "No dangling images."),
		e.prunePreview("images", "Prune unused", map[string]string{"all": "true"}, "Every image is used by a container."),
		e.prunePreview("volumes", "Prune unused", nil, "Every volume is mounted by a container."),
		e.prunePreview("networks", "Prune unused", nil, "No unused custom networks."),
		{ID: e.id("containers.prune"), Label: "Prune containers", Icon: icon("eraser"), RouteID: e.id("containers.prune"), Confirm: true, ConfirmText: "Remove every stopped container listed? This cannot be undone."},
		{ID: e.id("images.prune"), Label: "Prune images", Icon: icon("eraser"), RouteID: e.id("images.prune"), Confirm: true, ConfirmText: "Remove every image listed? This cannot be undone."},
		{ID: e.id("volumes.prune"), Label: "Delete volumes", Icon: icon("eraser"), RouteID: e.id("volumes.prune"), Confirm: true, ConfirmText: "Permanently delete every volume listed, named ones included, and all their data?"},
		{ID: e.id("networks.prune"), Label: "Prune networks", Icon: icon("eraser"), RouteID: e.id("networks.prune"), Confirm: true, ConfirmText: "Remove every network listed?"},
	}
	if e.EngineShell {
		out = append(out, plugin.Action{ID: e.id("engine.shell"), Label: e.Title + " shell", Icon: icon("terminal"), RouteID: e.id("engine.shell"), Open: plugin.OpenDock, Panel: plugin.PanelTerminal, Params: map[string]string{"cols": "80", "rows": "24"}, Config: plugin.TerminalConfig{Zoom: true, Search: true}, Confirm: true, ConfirmText: "Open a " + e.Title + " shell with access to the " + e.Title + " daemon?"})
	}
	return append(out, e.ExtraActions...)
}

// prunePreview opens a dialog listing what the kind's prune would remove, with
// the prune itself and per-row removal offered from that list.
func (e Engine) prunePreview(kind, label string, params map[string]string, empty string) plugin.Action {
	id := kind + ".prune.preview"
	if params["all"] == "true" {
		id = kind + ".prune.unused.preview"
	}
	single := strings.TrimSuffix(kind, "s")
	return plugin.Action{
		ID: e.id(id), Label: label, Icon: icon("eraser"), RouteID: e.id(kind + ".prunable"), Params: params,
		Open: plugin.OpenDialog, Panel: plugin.PanelTable,
		Config: plugin.TableConfig{
			Columns:      PrunableColumns(),
			ActionIDs:    []string{e.id(kind + ".prune")},
			RowActionIDs: []string{e.id(single + ".remove")},
			EmptyText:    empty,
		},
	}
}
