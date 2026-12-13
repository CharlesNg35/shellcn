package filesystem

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type chownRequest struct {
	Paths []string `json:"paths"`
	Owner string   `json:"owner"`
	Group string   `json:"group"`
}

func chownSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Ownership", Fields: []plugin.Field{
		{
			Key: "paths", Label: "Selection", Type: plugin.FieldArray, Required: true,
			ItemLabel: "Path", AddLabel: "Add path", MinItems: 1,
			Item: &plugin.Field{Type: plugin.FieldText, Required: true, Placeholder: "/path/to/item"},
		},
		{Key: "owner", Label: "Owner", Type: plugin.FieldText, Placeholder: "user name or id", Help: "Leave empty to keep the current owner."},
		{Key: "group", Label: "Group", Type: plugin.FieldText, Placeholder: "group name or id", Help: "Leave empty to keep the current group."},
	}}}}
}

// maxID is the largest usable id: (uint32)-1 means "leave unchanged" to chown.
const maxID = 1<<32 - 2

// lookupID turns a name or a number into an id. Names resolve through the
// server's own account files when the backend can read them.
func lookupID(raw string, names map[int]string, kind string) (int, bool, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, false, nil
	}
	if strings.HasPrefix(raw, "-") {
		if _, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return 0, false, fmt.Errorf("%w: %s id must not be negative", plugin.ErrInvalidInput, kind)
		}
	}
	if isDigits(raw) {
		id, err := strconv.ParseUint(raw, 10, 32)
		if err != nil || id > maxID {
			return 0, false, fmt.Errorf("%w: %s id must be at most %d", plugin.ErrInvalidInput, kind, uint64(maxID))
		}
		return int(id), true, nil
	}
	for id, name := range names {
		if name == raw {
			return id, true, nil
		}
	}
	return 0, false, fmt.Errorf("%w: unknown %s %q", plugin.ErrInvalidInput, kind, raw)
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

func (h handlers) chown(rc *plugin.RequestContext) (any, error) {
	c, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	chowner, ok := c.(Chowner)
	if !ok {
		return nil, errUnsupported("chown")
	}
	var req chownRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	// Recorded before validation, so a refused attempt still names its targets.
	rc.AuditDetail("paths", plugin.AuditList(req.Paths))
	rc.AuditDetail("owner", req.Owner)
	rc.AuditDetail("group", req.Group)
	paths, err := resolvePaths(req.Paths)
	if err != nil {
		return nil, err
	}
	var users, groups map[int]string
	if namer, ok := c.(OwnerNamer); ok {
		users, groups = namer.OwnerNames(rc.Ctx)
	}
	uid, setUID, err := lookupID(req.Owner, users, "owner")
	if err != nil {
		return nil, err
	}
	gid, setGID, err := lookupID(req.Group, groups, "group")
	if err != nil {
		return nil, err
	}
	if !setUID && !setGID {
		return nil, fmt.Errorf("%w: an owner or a group is required", plugin.ErrInvalidInput)
	}
	rc.AuditDetail("paths", plugin.AuditList(paths))
	if setUID {
		rc.AuditDetail("uid", strconv.Itoa(uid))
	}
	if setGID {
		rc.AuditDetail("gid", strconv.Itoa(gid))
	}
	previous := make([]string, 0, len(paths))
	defer func() { rc.AuditDetail("previous", plugin.AuditList(previous)) }()
	for _, p := range paths {
		info, err := c.Stat(rc.Ctx, p)
		if err != nil {
			return nil, mapClientError(c, err)
		}
		curUID, curGID, known := chowner.Owner(info)
		if !known && (!setUID || !setGID) {
			return nil, errUnsupported("changing only the owner or only the group")
		}
		u, g := uid, gid
		if !setUID {
			u = curUID
		}
		if !setGID {
			g = curGID
		}
		if known {
			previous = append(previous, fmt.Sprintf("%s=%d:%d", p, curUID, curGID))
		}
		if err := chowner.Chown(rc.Ctx, p, u, g); err != nil {
			return nil, mapClientError(c, err)
		}
	}
	return map[string]bool{"ok": true}, nil
}
