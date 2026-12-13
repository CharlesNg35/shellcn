package filesystem

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Optional Client capabilities. The base Client interface stays minimal so every
// backend keeps working; handlers type-assert these and report a clean
// unsupported error when a backend doesn't implement one.

// Copier copies a file or a whole folder server-side in one call (WebDAV COPY,
// an object-store prefix copy). Backends without one get the generic tree walk.
type Copier interface {
	Copy(ctx context.Context, src, dst string) error
}

// Chmodder changes a path's permission bits.
type Chmodder interface {
	Chmod(ctx context.Context, p string, mode fs.FileMode) error
}

func errUnsupported(op string) error {
	return fmt.Errorf("%w: %s is not supported by this backend", plugin.ErrInvalidInput, op)
}

type pathsRequest struct {
	Paths []string `json:"paths"`
}

type fileOperationRequest struct {
	Paths       []string `json:"paths"`
	Destination string   `json:"destination"`
	Overwrite   bool     `json:"overwrite"`
}

type chmodRequest struct {
	Paths []string `json:"paths"`
	Mode  string   `json:"mode"`
}

func pathsSchema(groupName string) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: groupName, Fields: []plugin.Field{
		{
			Key: "paths", Label: "Selection", Type: plugin.FieldArray, Required: true,
			ItemLabel: "Path", AddLabel: "Add path", MinItems: 1,
			Item: &plugin.Field{Type: plugin.FieldText, Required: true, Placeholder: "/path/to/item"},
		},
	}}}}
}

func fileOperationSchema(groupName string) *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: groupName, Fields: []plugin.Field{
		{
			Key: "paths", Label: "Selection", Type: plugin.FieldArray, Required: true,
			ItemLabel: "Path", AddLabel: "Add path", MinItems: 1,
			Item: &plugin.Field{Type: plugin.FieldText, Required: true, Placeholder: "/path/to/item"},
		},
		{Key: "destination", Label: "Destination folder", Type: plugin.FieldText, Required: true, Placeholder: "/target/folder"},
		{Key: "overwrite", Label: "Replace existing items", Type: plugin.FieldToggle},
	}}}}
}

func chmodSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Permissions", Fields: []plugin.Field{
		{
			Key: "paths", Label: "Selection", Type: plugin.FieldArray, Required: true,
			ItemLabel: "Path", AddLabel: "Add path", MinItems: 1,
			Item: &plugin.Field{Type: plugin.FieldText, Required: true, Placeholder: "/path/to/item"},
		},
		{
			Key: "mode", Label: "Octal mode", Type: plugin.FieldAutocomplete, Required: true,
			Placeholder: "0644", Help: "Use a 3 or 4 digit octal mode, such as 0644 for files or 0755 for folders.",
			Options: []plugin.Option{
				{Label: "0644 - owner write, everyone read", Value: "0644"},
				{Label: "0600 - owner read/write only", Value: "0600"},
				{Label: "0755 - executable folder/script", Value: "0755"},
				{Label: "0700 - owner-only folder/script", Value: "0700"},
			},
			Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^0?[0-7]{3,4}$`, Message: "Enter a 3 or 4 digit octal mode, e.g. 0644."}},
		},
	}}}}
}

// resolvePaths validates and cleans each requested path, rejecting an empty
// selection or any malformed (e.g. traversal) entry.
func resolvePaths(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: no paths provided", plugin.ErrInvalidInput)
	}
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		clean, err := cleanRemotePath(r)
		if err != nil {
			return nil, err
		}
		if clean == "/" {
			return nil, fmt.Errorf("%w: refusing to operate on root", plugin.ErrInvalidInput)
		}
		out = append(out, clean)
	}
	return out, nil
}

// parseMode parses an octal permission string (e.g. "0644" or "755").
func parseMode(raw string) (fs.FileMode, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("%w: mode is required", plugin.ErrInvalidInput)
	}
	v, err := strconv.ParseUint(raw, 8, 32)
	if err != nil || v > 0o7777 {
		return 0, fmt.Errorf("%w: invalid octal mode %q", plugin.ErrInvalidInput, raw)
	}
	return fs.FileMode(v), nil
}

func (h handlers) moveEntries(rc *plugin.RequestContext) (any, error) {
	c, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	var req fileOperationRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	paths, dest, err := resolveFileOperation(req)
	if err != nil {
		return nil, err
	}
	existing, err := checkTargets(rc.Ctx, c, paths, dest, req.Overwrite)
	if err != nil {
		return nil, err
	}
	for i, src := range paths {
		target := joinRemote(dest, path.Base(src))
		if prior := existing[i]; prior != nil && prior.IsDir() && !isLink(prior) {
			return nil, partial("moved", i, len(paths), "", false, fmt.Errorf("%w: a folder named %s already exists in %s; rename or delete it first", plugin.ErrConflict, path.Base(target), dest))
		}
		if existing[i] != nil {
			err = replaceEntry(rc.Ctx, c, src, target)
		} else {
			err = mapClientError(c, c.Rename(rc.Ctx, src, target))
		}
		if err != nil {
			return nil, partial("moved", i, len(paths), "", false, err)
		}
	}
	return map[string]bool{"ok": true}, nil
}

// copyEntries copies with a server-side Copier when the backend has one, and
// otherwise walks the tree generically.
func (h handlers) copyEntries(rc *plugin.RequestContext) (any, error) {
	c, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	var req fileOperationRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	paths, dest, err := resolveFileOperation(req)
	if err != nil {
		return nil, err
	}
	existing, err := checkTargets(rc.Ctx, c, paths, dest, req.Overwrite)
	if err != nil {
		return nil, err
	}
	copier, native := c.(Copier)
	walker := &treeCopy{ctx: rc.Ctx, client: c}
	for i, src := range paths {
		target := joinRemote(dest, path.Base(src))
		walker.written = 0
		if native {
			err = mapClientError(c, copier.Copy(rc.Ctx, src, target))
		} else {
			err = walker.copy(src, target, 0, existing[i])
		}
		if err != nil {
			return nil, partial("copied", i, len(paths), path.Base(src), walker.written > 0, err)
		}
	}
	return map[string]bool{"ok": true}, nil
}

// checkTargets validates every item before anything changes, so a conflict
// never leaves a batch half done.
func checkTargets(ctx context.Context, c Client, paths []string, dest string, overwrite bool) ([]os.FileInfo, error) {
	existing := make([]os.FileInfo, len(paths))
	for i, src := range paths {
		info, err := checkTarget(ctx, c, src, joinRemote(dest, path.Base(src)), overwrite)
		if err != nil {
			return nil, err
		}
		existing[i] = info
	}
	return existing, nil
}

func resolveFileOperation(req fileOperationRequest) ([]string, string, error) {
	paths, err := resolvePaths(req.Paths)
	if err != nil {
		return nil, "", err
	}
	dest, err := cleanRemotePath(req.Destination)
	if err != nil {
		return nil, "", err
	}
	return paths, dest, nil
}

func (h handlers) chmod(rc *plugin.RequestContext) (any, error) {
	c, err := h.resolve(rc)
	if err != nil {
		return nil, err
	}
	chmodder, ok := c.(Chmodder)
	if !ok {
		return nil, errUnsupported("chmod")
	}
	var req chmodRequest
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	rc.AuditDetail("paths", plugin.AuditList(req.Paths))
	rc.AuditDetail("mode", req.Mode)
	mode, err := parseMode(req.Mode)
	if err != nil {
		return nil, err
	}
	paths, err := resolvePaths(req.Paths)
	if err != nil {
		return nil, err
	}
	rc.AuditDetail("paths", plugin.AuditList(paths))
	rc.AuditDetail("mode", fmt.Sprintf("%04o", mode))
	previous := make([]string, 0, len(paths))
	defer func() { rc.AuditDetail("previous", plugin.AuditList(previous)) }()
	for _, p := range paths {
		info, err := c.Stat(rc.Ctx, p)
		if err != nil {
			return nil, mapClientError(c, err)
		}
		previous = append(previous, fmt.Sprintf("%s=%04o", p, unixMode(info.Mode())))
		if err := chmodder.Chmod(rc.Ctx, p, mode); err != nil {
			return nil, mapClientError(c, err)
		}
	}
	return map[string]bool{"ok": true}, nil
}
