package sshsftp

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pkg/sftp"

	"github.com/charlesng35/shellcn/plugins/shared/filesystem"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type snippet struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type snippetRequest struct {
	Name string `json:"name" validate:"required"`
	Body string `json:"body" validate:"required"`
}

type snippetRunResult struct {
	OK        bool   `json:"ok"`
	Command   string `json:"command,omitempty"`
	Output    string `json:"output"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Routes returns the shared SFTP route handlers using the provided route prefix.
func Routes(prefix, protocol string, includeShell bool) []plugin.Route {
	routes := filesystem.RoutesFor(filesystem.Spec{Prefix: prefix, Group: "sftp", Protocol: protocol, Resolve: resolveFS})
	if includeShell {
		routes = append([]plugin.Route{{
			ID: prefix + ".shell", Method: plugin.MethodWS, Path: "/shell",
			Permission: protocol + ".shell", Risk: plugin.RiskPrivileged,
			AuditEvent: protocol + ".shell", Input: terminalSchema(), Stream: shell,
		}}, routes...)
		routes = append(
			routes,
			plugin.Route{ID: prefix + ".snippet.list", Method: plugin.MethodGet, Path: "/snippets", Permission: protocol + ".snippets.read", Risk: plugin.RiskSafe, AuditEvent: protocol + ".snippet.list", Handle: snippetList()},
			plugin.Route{ID: prefix + ".snippet.create", Method: plugin.MethodPost, Path: "/snippets", Permission: protocol + ".snippets.write", Risk: plugin.RiskWrite, AuditEvent: protocol + ".snippet.create", Input: snippetSchema(), Handle: snippetCreate()},
			plugin.Route{ID: prefix + ".snippet.run", Method: plugin.MethodPost, Path: "/snippets/{id}/run", Permission: protocol + ".snippets.run", Risk: plugin.RiskPrivileged, AuditEvent: protocol + ".snippet.run", Timeout: 30 * time.Second, Handle: snippetRun()},
			plugin.Route{ID: prefix + ".snippet.delete", Method: plugin.MethodDelete, Path: "/snippets/{id}", Permission: protocol + ".snippets.delete", Risk: plugin.RiskDestructive, AuditEvent: protocol + ".snippet.delete", Handle: snippetDelete()},
		)
	}
	return routes
}

func terminalSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Terminal", Fields: []plugin.Field{
		{Key: "cols", Label: "Columns", Type: plugin.FieldNumber},
		{Key: "rows", Label: "Rows", Type: plugin.FieldNumber},
	}}}}
}

func snippetSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Snippet", Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true, Placeholder: "Restart web service"},
		{Key: "body", Label: "Command", Type: plugin.FieldTextarea, Required: true, Placeholder: "sudo systemctl restart nginx"},
	}}}}
}

func shell(rc *plugin.RequestContext, client plugin.ClientStream) error {
	ch, err := rc.Session.OpenChannel(rc.Ctx, plugin.ChannelRequest{Kind: plugin.StreamTerminal, Params: terminalParams(rc.Query())})
	if err != nil {
		return err
	}
	defer func() { _ = ch.Close() }()

	errc := make(chan error, 2)
	go func() {
		_, err := io.Copy(client, ch)
		errc <- err
	}()
	go func() {
		errc <- plugin.CopyTerminalInput(ch, client)
	}()
	select {
	case <-client.Context().Done():
		return nil
	case err := <-errc:
		if err == io.EOF {
			return nil
		}
		return err
	}
}

func terminalParams(q url.Values) map[string]string {
	params := map[string]string{}
	for _, key := range []string{"cols", "rows"} {
		if v := q.Get(key); v != "" {
			params[key] = v
		}
	}
	return params
}

func fsSession(rc *plugin.RequestContext) (*sftp.Client, error) {
	s, err := Unwrap(rc.Session)
	if err != nil {
		return nil, err
	}
	return s.Filesystem()
}

func snippetList() plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) {
		snippets := newSnippetStore(rc.Storage)
		if snippets == nil {
			return nil, plugin.ErrNotSupported
		}
		rows, err := snippets.List(rc.Ctx)
		if err != nil {
			return nil, err
		}
		req, err := rc.Page()
		if err != nil {
			return nil, err
		}
		return pageSnippets(rows, req), nil
	}
}

func snippetCreate() plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) {
		snippets := newSnippetStore(rc.Storage)
		if snippets == nil {
			return nil, plugin.ErrNotSupported
		}
		var req snippetRequest
		if err := rc.Bind(&req); err != nil {
			return nil, err
		}
		now := time.Now()
		sn := storedSnippet{
			ID:        uuid.NewString(),
			Name:      strings.TrimSpace(req.Name),
			Body:      strings.TrimSpace(req.Body),
			CreatedAt: now, UpdatedAt: now,
		}
		if sn.Name == "" || sn.Body == "" {
			return nil, plugin.ErrInvalidInput
		}
		if err := snippets.Create(rc.Ctx, &sn); err != nil {
			return nil, err
		}
		return snippetFromModel(sn), nil
	}
}

func snippetRun() plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) {
		sn, err := ownedSnippet(rc)
		if err != nil {
			return nil, err
		}
		return snippetRunResult{OK: true, Command: sn.Body}, nil
	}
}

func snippetDelete() plugin.Handler {
	return func(rc *plugin.RequestContext) (any, error) {
		sn, err := ownedSnippet(rc)
		if err != nil {
			return nil, err
		}
		snippets := newSnippetStore(rc.Storage)
		if snippets == nil {
			return nil, plugin.ErrNotSupported
		}
		if err := snippets.Delete(rc.Ctx, sn.ID); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}
}

func ownedSnippet(rc *plugin.RequestContext) (storedSnippet, error) {
	snippets := newSnippetStore(rc.Storage)
	if snippets == nil {
		return storedSnippet{}, plugin.ErrNotSupported
	}
	return snippets.Get(rc.Ctx, rc.Param("id"))
}

func pageSnippets(rows []storedSnippet, req plugin.PageRequest) plugin.Page[snippet] {
	offset := cursorOffset(req.Cursor)
	if offset < 0 || offset > len(rows) {
		offset = 0
	}
	limit := req.Limit
	if limit <= 0 {
		limit = plugin.DefaultPageLimit
	}
	end := offset + limit
	if end > len(rows) {
		end = len(rows)
	}
	next := ""
	if end < len(rows) {
		next = base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(end)))
	}
	items := make([]snippet, 0, end-offset)
	for _, row := range rows[offset:end] {
		items = append(items, snippetFromModel(row))
	}
	total := len(rows)
	return plugin.Page[snippet]{Items: items, NextCursor: next, Total: &total}
}

func snippetFromModel(sn storedSnippet) snippet {
	return snippet(sn)
}

func cursorOffset(cursor string) int {
	if cursor == "" {
		return 0
	}
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(string(raw))
	if err != nil {
		return 0
	}
	return n
}

func mapFileError(err error) error {
	if err == nil {
		return nil
	}
	if os.IsNotExist(err) {
		return plugin.ErrNotFound
	}
	if os.IsPermission(err) {
		return plugin.ErrForbidden
	}
	return fmt.Errorf("%w: %v", plugin.ErrUnavailable, err)
}

func joinRemote(dir, name string) string {
	if dir == "/" {
		return "/" + name
	}
	return path.Join(dir, name)
}
