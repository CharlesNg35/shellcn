package sshsftp

import (
	"net/url"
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

	return plugin.ServeTerminal(client, ch)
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
		return pageSnippets(rc, rows)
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

// pageSnippets serves the snippet list through the shared in-memory list
// contract, so the grid's search, column filters and sort all apply.
func pageSnippets(rc *plugin.RequestContext, stored []storedSnippet) (plugin.Page[plugin.TableRow], error) {
	rows := make([]plugin.TableRow, 0, len(stored))
	for _, sn := range stored {
		rows = append(rows, plugin.TableRow{
			"id": sn.ID, "name": sn.Name, "body": sn.Body,
			"createdAt": sn.CreatedAt.UTC().Format(time.RFC3339Nano),
			"updatedAt": sn.UpdatedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "name"})
}

func snippetFromModel(sn storedSnippet) snippet {
	return snippet(sn)
}
