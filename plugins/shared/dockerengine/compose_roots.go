package dockerengine

import (
	"context"
	"fmt"
	"path"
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
		Help:        "Host folders that hold Compose projects, one absolute path per line. The Compose file editor opens and deploys files only inside these folders, whatever a container's labels claim; leave it empty to keep the editor off. Only an administrator can change this.",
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

// CheckComposeRoots reports roots that are not absolute, clean, plain host
// folders outside the system trees.
func CheckComposeRoots(_ context.Context, config map[string]any) ([]plugin.FieldError, error) {
	raw, _ := config[ComposeRootsKey].(string)
	var bad []string
	for _, r := range ComposeRoots(raw) {
		if !path.IsAbs(r) || path.Clean(r) != r || r == "/" || !plainPath(r) || inSystemTree(r) || shadowsHelper(r) {
			bad = append(bad, r)
		}
	}
	if len(bad) == 0 {
		return nil, nil
	}
	return []plugin.FieldError{{
		Field: ComposeRootsKey, Path: ComposeRootsKey,
		Message: fmt.Sprintf("Use absolute folders without spaces, outside system directories such as /etc, /var/lib/docker or /tmp, and not / itself: %s", strings.Join(bad, ", ")),
	}}, nil
}
