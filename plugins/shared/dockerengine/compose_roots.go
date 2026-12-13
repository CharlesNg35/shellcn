package dockerengine

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// ComposeRootsKey is the connection setting listing the host folders the
// Compose editor may open.
const ComposeRootsKey = "compose_roots"

// ComposeRootsField is the admin-only connection setting for the Compose
// editor's project roots.
func ComposeRootsField() plugin.Field {
	return plugin.Field{
		Key: ComposeRootsKey, Label: "Compose project roots", Type: plugin.FieldTextarea, AdminOnly: true,
		Placeholder: "/srv/stacks\n/opt/compose",
		Help:        "Host folders that hold Compose projects, one absolute path per line. The Compose file editor opens and deploys files only inside these folders, whatever a container's labels claim; leave it empty to keep the editor off.",
	}
}

// ComposeRoots reads the configured roots, one per line, skipping blanks.
func ComposeRoots(raw string) []string {
	var out []string
	for _, l := range strings.Split(raw, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// ComposeRootPinsKey is the connection setting recording, for each root, the
// filesystem and folder the Docker host mounts for it.
const ComposeRootPinsKey = "compose_root_pins"

// ComposeRootPinsField holds the pins "Pin roots" records on the Docker host.
func ComposeRootPinsField() plugin.Field {
	return plugin.Field{
		Key: ComposeRootPinsKey, Label: "Root pins", Type: plugin.FieldTextarea, AdminOnly: true,
		Help:        "What each root is on the Docker host, its filesystem and folder, recorded by Pin roots through the connection's agent. The editor refuses a root that no longer matches its pin, such as one replaced by a link. Pin again after changing the roots or moving a root.",
		Placeholder: "Not pinned yet. Use Pin roots.",
		Probe:       &plugin.FieldProbe{Label: "Pin roots", ConfirmLabel: "Use these pins", Requires: []string{ComposeRootsKey}, Target: []string{ComposeRootsKey}, Exclusive: true},
	}
}

// rootPin is a root's mount as the kernel lists it: the filesystem's device
// and the folder within that filesystem.
type rootPin struct{ dev, folder string }

var (
	pinDevice = regexp.MustCompile(`^[0-9]+:[0-9]+$`)
	pinFolder = regexp.MustCompile(`^/[^\s\\]*$`)
)

func (p rootPin) valid() bool {
	return pinDevice.MatchString(p.dev) && pinFolder.MatchString(p.folder) && p.folder != "/" && path.Clean(p.folder) == p.folder
}

// pins reports whether p can pin root: the host mounts the root from the
// folder its path names, exactly as the editor checks at open time. A root
// that is a link mounts its target instead, and is refused.
func (p rootPin) pins(root string) bool {
	return p.valid() && p.folder == root
}

func (p rootPin) String() string { return p.dev + " " + p.folder }

// composeRootPins reads "root device folder" lines into pins by root.
func composeRootPins(raw string) map[string]rootPin {
	out := map[string]rootPin{}
	for _, l := range strings.Split(raw, "\n") {
		if f := strings.Fields(l); len(f) == 3 {
			out[f[0]] = rootPin{dev: f[1], folder: f[2]}
		}
	}
	return out
}

// usableRoots are the configured roots that pass the checks a save applies,
// for a config that reached storage some other way.
func usableRoots(raw string) []string {
	var out []string
	for _, r := range ComposeRoots(raw) {
		if validRoot(r) {
			out = append(out, r)
		}
	}
	return out
}

func validRoot(r string) bool {
	return path.IsAbs(r) && path.Clean(r) == r && r != "/" && plainPath(r) && !inSystemTree(r) && !shadowsHelper(r)
}

// CheckComposeRoots reports roots that are not absolute, clean, plain host
// folders outside the system trees, and roots without a valid pin.
func CheckComposeRoots(_ context.Context, config map[string]any) ([]plugin.FieldError, error) {
	raw, _ := config[ComposeRootsKey].(string)
	pinsRaw, _ := config[ComposeRootPinsKey].(string)
	pins := composeRootPins(pinsRaw)
	var bad, unpinned []string
	for _, r := range ComposeRoots(raw) {
		if !validRoot(r) {
			bad = append(bad, r)
		} else if pin, ok := pins[r]; !ok || !pin.pins(r) {
			unpinned = append(unpinned, r)
		}
	}
	var out []plugin.FieldError
	if len(bad) > 0 {
		out = append(out, plugin.FieldError{
			Field: ComposeRootsKey, Path: ComposeRootsKey,
			Message: fmt.Sprintf("Use absolute folders without spaces, outside system directories such as /etc, /var/lib/docker or /tmp, and not / itself: %s", strings.Join(bad, ", ")),
		})
	}
	if len(unpinned) > 0 {
		out = append(out, plugin.FieldError{
			Field: ComposeRootPinsKey, Path: ComposeRootPinsKey,
			Message: fmt.Sprintf("Pin roots to record what %s is on the Docker host before saving, or clear Compose project roots to save the other settings.", strings.Join(unpinned, ", ")),
		})
	}
	return out, nil
}

// pinScript prints the kernel's device and folder for the root's mount.
const pinScript = `awk -v m=` + composeRootMount + ` '$5==m {print $3, $4}' ` + composeMountInfo

// ProbeComposeRoots records each configured root's pin by mounting it in a
// helper container on the Docker host and reading the mount the kernel made.
func ProbeComposeRoots(ctx context.Context, req plugin.ProbeRequest, defaultSocket string) (plugin.ProbeResult, error) {
	raw, _ := req.Config[ComposeRootsKey].(string)
	roots := ComposeRoots(raw)
	for _, r := range roots {
		if !validRoot(r) {
			return plugin.ProbeResult{}, plugin.Explain(plugin.ErrInvalidInput, "Fix the Compose project roots first: %s is not a folder the editor can use.", r)
		}
	}
	if len(roots) == 0 {
		return plugin.ProbeResult{}, plugin.Explain(plugin.ErrInvalidInput, "List the Compose project roots first, then pin them.")
	}
	sess, err := Connect(ctx, plugin.ConnectConfig{Transport: plugin.TransportAgent, Config: req.Config, Net: req.Net}, defaultSocket)
	if err != nil {
		return plugin.ProbeResult{}, err
	}
	s := sess.(*Session)
	defer func() { _ = s.Close() }()
	var lines []string
	var details []plugin.ProbeDetail
	for _, r := range roots {
		res, err := s.runComposeHelper(ctx, composeProject{root: r, workdir: r}, helperRun{script: pinScript})
		if errors.Is(err, plugin.ErrNotSupported) {
			return plugin.ProbeResult{}, plugin.Explain(plugin.ErrInvalidInput, "%s is not a folder on the Docker host. Create it there, or fix the root.", r)
		}
		if err != nil {
			return plugin.ProbeResult{}, err
		}
		f := strings.Fields(res.stdout)
		if res.code != 0 || len(f) != 2 {
			return plugin.ProbeResult{}, plugin.Explain(plugin.ErrUnavailable, "Could not read how the Docker host mounts %s.", r)
		}
		pin := rootPin{dev: f[0], folder: f[1]}
		if pin.folder == "/" {
			return plugin.ProbeResult{}, plugin.Explain(plugin.ErrInvalidInput, "%s is the top of its own filesystem, which a symlink to another filesystem would look the same as. Use a folder inside it as the root.", r)
		}
		if !pin.pins(r) {
			return plugin.ProbeResult{}, plugin.Explain(plugin.ErrInvalidInput, "The Docker host mounts %s from %s, not from %s itself: it is a link to another folder, or a filesystem of its own. Use a folder whose path on the host is its own as the root.", r, pin.folder, r)
		}
		lines = append(lines, r+" "+pin.String())
		details = append(details, plugin.ProbeDetail{Label: r, Value: "device " + pin.dev + ", folder " + pin.folder})
	}
	value := strings.Join(lines, "\n")
	current, _ := req.Config[ComposeRootPinsKey].(string)
	res := plugin.ProbeResult{
		Value: value, Details: details, Match: plugin.ProbeMatchNew,
		Summary: "How the Docker host mounts each Compose project root now.",
		Note:    "Check that each folder is the one you mean on the Docker host. The editor then refuses a root that stops matching its pin.",
	}
	switch strings.TrimSpace(current) {
	case value:
		res.Match, res.Note = plugin.ProbeMatchSame, "These match the pins already saved for this connection."
	case "":
	default:
		res.Match, res.Note = plugin.ProbeMatchChanged, "These differ from the pins saved for this connection: a root was added, moved, or replaced since. Use them only if that change was intended."
	}
	return res, nil
}
