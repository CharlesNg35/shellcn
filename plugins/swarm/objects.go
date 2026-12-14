package swarm

import (
	"fmt"
	"strings"
	"time"

	"github.com/moby/moby/api/types/swarm"
	dockerclient "github.com/moby/moby/client"

	"github.com/charlesng35/shellcn/plugins/shared/dockerengine"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Secrets and configs are the swarm's shared payloads. A secret's data never
// leaves the daemon (the API does not return it); a config's data is readable.

func secretConfigColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Name", Sortable: true, Filterable: true},
		{Key: "usedBy", Label: "Used by"},
		{Key: "services", Label: "Services", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "stack", Label: "Stack", Sortable: true, Filterable: true},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnRelativeTime, Sortable: true, Filterable: true},
		{Key: "updatedAt", Label: "Updated", Type: plugin.ColumnRelativeTime, Sortable: true, Filterable: true},
	}
}

func payloadDetailConfig(kind string) plugin.ObjectDetailConfig {
	fields := []plugin.ObjectDetailField{
		{Key: "id", Label: "ID", Copy: true},
		{Key: "name", Label: "Name", Copy: true},
		{Key: "usedBy", Label: "Used by"},
		{Key: "stack", Label: "Stack"},
		{Key: "createdAt", Label: "Created", Type: plugin.ColumnDateTime},
		{Key: "updatedAt", Label: "Updated", Type: plugin.ColumnDateTime},
		{Key: "labels", Label: "Labels", Type: plugin.ColumnJSON},
	}
	if kind == "secret" {
		fields = append(fields, plugin.ObjectDetailField{Key: "driver", Label: "Driver"})
	}
	return plugin.ObjectDetailConfig{RawToggle: true, Sections: []plugin.ObjectDetailSection{{Title: strings.ToUpper(kind[:1]) + kind[1:], Fields: fields}}}
}

func secretResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "secret", Title: "Secrets", List: plugin.DataSource{RouteID: "swarm.secrets.list"}, Columns: secretConfigColumns(),
		Actions: plugin.ResourceActions{
			Toolbar: []string{"swarm.secret.create"},
			Row:     []string{"swarm.secret.remove"},
			Detail:  []string{"swarm.secret.remove"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "swarm.secret.overview", Params: map[string]string{"id": "${resource.uid}"}}, Config: payloadDetailConfig("secret")},
			},
		},
	}
}

func configResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "config", Title: "Configs", List: plugin.DataSource{RouteID: "swarm.configs.list"}, Columns: secretConfigColumns(),
		Actions: plugin.ResourceActions{
			Toolbar: []string{"swarm.config.create"},
			Row:     []string{"swarm.config.remove"},
			Detail:  []string{"swarm.config.remove"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "swarm.config.overview", Params: map[string]string{"id": "${resource.uid}"}}, Config: payloadDetailConfig("config")},
				{Key: "data", Label: "Data", Icon: plugin.Lucide("file-text"), Type: plugin.PanelDocument, Source: &plugin.DataSource{RouteID: "swarm.config.overview", Params: map[string]string{"id": "${resource.uid}"}}, Config: plugin.DocumentConfig{ContentField: "data"}},
			},
		},
	}
}

func payloadActions() []plugin.Action {
	return []plugin.Action{
		{ID: "swarm.secret.create", Label: "Create secret", Icon: plugin.Lucide("plus"), RouteID: "swarm.secret.create"},
		{ID: "swarm.secret.remove", Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: "swarm.secret.remove", Params: map[string]string{"id": "${resource.uid}"}, Confirm: true, ConfirmText: "Services that still use it cannot start new tasks until it is recreated.", Target: "${resource.name}", OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "secret", Other: "secrets"}},
		{ID: "swarm.config.create", Label: "Create config", Icon: plugin.Lucide("plus"), RouteID: "swarm.config.create"},
		{ID: "swarm.config.remove", Label: "Remove", Icon: plugin.Lucide("trash"), RouteID: "swarm.config.remove", Params: map[string]string{"id": "${resource.uid}"}, Confirm: true, Target: "${resource.name}", OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "config", Other: "configs"}},
	}
}

func payloadRoutes() []plugin.Route {
	return []plugin.Route{
		{ID: "swarm.secrets.list", Method: plugin.MethodGet, Path: "/secrets", Permission: "swarm.secrets.read", Risk: plugin.RiskSafe, AuditEvent: "swarm.secrets.list", Handle: listSecrets},
		{ID: "swarm.secret.overview", Method: plugin.MethodGet, Path: "/secrets/{id}/overview", Permission: "swarm.secrets.read", Risk: plugin.RiskSafe, AuditEvent: "swarm.secret.overview", Handle: secretOverview},
		{ID: "swarm.secret.create", Method: plugin.MethodPost, Path: "/secrets", Permission: "swarm.secrets.write", Risk: plugin.RiskWrite, AuditEvent: "swarm.secret.create", Input: payloadCreateSchema(true), Handle: createSecret},
		{ID: "swarm.secret.remove", Method: plugin.MethodDelete, Path: "/secrets/{id}", Permission: "swarm.secrets.delete", Risk: plugin.RiskDestructive, AuditEvent: "swarm.secret.remove", Handle: removeSecret},
		{ID: "swarm.configs.list", Method: plugin.MethodGet, Path: "/configs", Permission: "swarm.configs.read", Risk: plugin.RiskSafe, AuditEvent: "swarm.configs.list", Handle: listConfigs},
		{ID: "swarm.config.overview", Method: plugin.MethodGet, Path: "/configs/{id}/overview", Permission: "swarm.configs.read", Risk: plugin.RiskSafe, AuditEvent: "swarm.config.overview", Handle: configOverview},
		{ID: "swarm.config.create", Method: plugin.MethodPost, Path: "/configs", Permission: "swarm.configs.write", Risk: plugin.RiskWrite, AuditEvent: "swarm.config.create", Input: payloadCreateSchema(false), Handle: createConfig},
		{ID: "swarm.config.remove", Method: plugin.MethodDelete, Path: "/configs/{id}", Permission: "swarm.configs.delete", Risk: plugin.RiskDestructive, AuditEvent: "swarm.config.remove", Handle: removeConfig},
	}
}

func payloadCreateSchema(secret bool) *plugin.Schema {
	data := plugin.Field{Key: "data", Label: "Data", Type: plugin.FieldTextarea, Required: true, Placeholder: "server {\n  listen 80;\n}"}
	group := "Config"
	if secret {
		data = plugin.Field{Key: "data", Label: "Value", Type: plugin.FieldPassword, Required: true, Secret: true, Help: "Stored encrypted in the swarm's Raft log; it cannot be read back."}
		group = "Secret"
	}
	return &plugin.Schema{Groups: []plugin.Group{{Name: group, Fields: []plugin.Field{
		{Key: "name", Label: "Name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[A-Za-z0-9][A-Za-z0-9_.-]*$`, Message: "Use letters, numbers, dots, underscores, or dashes."}}},
		data,
		{Key: "labels", Label: "Labels", Type: plugin.FieldMap, Item: &plugin.Field{Key: "value", Label: "Value", Type: plugin.FieldText}, KeyLabel: "Key", AddLabel: "Add label"},
	}}}}
}

// payloadUsers maps a secret or config ID to the services that mount it.
func payloadUsers(rc *plugin.RequestContext, cli *dockerclient.Client) (secrets, configs map[string][]string, err error) {
	res, err := cli.ServiceList(rc.Ctx, dockerclient.ServiceListOptions{})
	if err != nil {
		return nil, nil, err
	}
	secrets, configs = map[string][]string{}, map[string][]string{}
	for _, svc := range res.Items {
		cs := svc.Spec.TaskTemplate.ContainerSpec
		if cs == nil {
			continue
		}
		for _, s := range cs.Secrets {
			if s != nil {
				secrets[s.SecretID] = append(secrets[s.SecretID], svc.Spec.Name)
			}
		}
		for _, c := range cs.Configs {
			if c != nil {
				configs[c.ConfigID] = append(configs[c.ConfigID], svc.Spec.Name)
			}
		}
	}
	return secrets, configs, nil
}

func payloadRow(kind, id, name string, labels map[string]string, meta swarm.Meta, users []string) dockerengine.Row {
	return dockerengine.Row{
		"id":          id,
		"name":        name,
		"usedBy":      strings.Join(users, ", "),
		"services":    len(users),
		"stack":       labels[stackNamespaceLabel],
		"labels":      labels,
		"createdAt":   timeOrEmpty(meta.CreatedAt),
		"updatedAt":   timeOrEmpty(meta.UpdatedAt),
		plugin.RowRef: plugin.ResourceIdentity{Kind: kind, Name: name, UID: id},
	}
}

func timeOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func listSecrets(rc *plugin.RequestContext) (any, error) {
	return listPayloads(rc, "secret", func(cli *dockerclient.Client) ([]payloadItem, error) {
		res, err := cli.SecretList(rc.Ctx, dockerclient.SecretListOptions{})
		items := make([]payloadItem, len(res.Items))
		for i, s := range res.Items {
			items[i] = payloadItem{s.ID, s.Spec.Name, s.Spec.Labels, s.Meta}
		}
		return items, err
	})
}

func secretOverview(rc *plugin.RequestContext) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	res, err := cli.SecretInspect(rc.Ctx, rc.Param("id"), dockerclient.SecretInspectOptions{})
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	users, _, err := payloadUsers(rc, cli)
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	s := res.Secret
	row := payloadRow("secret", s.ID, s.Spec.Name, s.Spec.Labels, s.Meta, users[s.ID])
	if s.Spec.Driver != nil {
		row["driver"] = s.Spec.Driver.Name
	}
	return row, nil
}

func listConfigs(rc *plugin.RequestContext) (any, error) {
	return listPayloads(rc, "config", func(cli *dockerclient.Client) ([]payloadItem, error) {
		res, err := cli.ConfigList(rc.Ctx, dockerclient.ConfigListOptions{})
		items := make([]payloadItem, len(res.Items))
		for i, c := range res.Items {
			items[i] = payloadItem{c.ID, c.Spec.Name, c.Spec.Labels, c.Meta}
		}
		return items, err
	})
}

// payloadItem is what a secret and a config share in a list row.
type payloadItem struct {
	id, name string
	labels   map[string]string
	meta     swarm.Meta
}

// listPayloads pages the secrets or configs (kind) list returns, each with the
// services that use it.
func listPayloads(rc *plugin.RequestContext, kind string, list func(cli *dockerclient.Client) ([]payloadItem, error)) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	items, err := list(cli)
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	secretUsers, configUsers, err := payloadUsers(rc, cli)
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	users := secretUsers
	if kind == "config" {
		users = configUsers
	}
	rows := make([]dockerengine.Row, 0, len(items))
	for _, it := range items {
		rows = append(rows, payloadRow(kind, it.id, it.name, it.labels, it.meta, users[it.id]))
	}
	return dockerengine.PageRows(rc, rows)
}

func configOverview(rc *plugin.RequestContext) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	res, err := cli.ConfigInspect(rc.Ctx, rc.Param("id"), dockerclient.ConfigInspectOptions{})
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	_, users, err := payloadUsers(rc, cli)
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	c := res.Config
	row := payloadRow("config", c.ID, c.Spec.Name, c.Spec.Labels, c.Meta, users[c.ID])
	row["data"] = string(c.Spec.Data)
	return row, nil
}

type payloadRequest struct {
	Name   string            `json:"name"`
	Data   string            `json:"data"`
	Labels map[string]string `json:"labels"`
}

func bindPayload(rc *plugin.RequestContext) (payloadRequest, error) {
	var req payloadRequest
	if err := rc.Bind(&req); err != nil {
		return req, err
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || req.Data == "" {
		return req, fmt.Errorf("%w: name and data are required", plugin.ErrInvalidInput)
	}
	if len(req.Data) > 500*1024 {
		return req, fmt.Errorf("%w: swarm payloads are limited to 500 KiB", plugin.ErrTooLarge)
	}
	return req, nil
}

func createSecret(rc *plugin.RequestContext) (any, error) {
	return createPayload(rc, func(cli *dockerclient.Client, spec swarm.Annotations, data []byte) (string, error) {
		res, err := cli.SecretCreate(rc.Ctx, dockerclient.SecretCreateOptions{Spec: swarm.SecretSpec{Annotations: spec, Data: data}})
		return res.ID, err
	})
}

func createConfig(rc *plugin.RequestContext) (any, error) {
	return createPayload(rc, func(cli *dockerclient.Client, spec swarm.Annotations, data []byte) (string, error) {
		res, err := cli.ConfigCreate(rc.Ctx, dockerclient.ConfigCreateOptions{Spec: swarm.ConfigSpec{Annotations: spec, Data: data}})
		return res.ID, err
	})
}

func createPayload(rc *plugin.RequestContext, create func(cli *dockerclient.Client, spec swarm.Annotations, data []byte) (string, error)) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	req, err := bindPayload(rc)
	if err != nil {
		return nil, err
	}
	id, err := create(cli, swarm.Annotations{Name: req.Name, Labels: req.Labels}, []byte(req.Data))
	if err != nil {
		return nil, dockerengine.DockerErr(err)
	}
	return map[string]any{"ok": true, "id": id}, nil
}

func removeSecret(rc *plugin.RequestContext) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	_, err = cli.SecretRemove(rc.Ctx, rc.Param("id"), dockerclient.SecretRemoveOptions{})
	return dockerengine.ActionResult{OK: err == nil}, dockerengine.DockerErr(err)
}

func removeConfig(rc *plugin.RequestContext) (any, error) {
	cli, err := client(rc)
	if err != nil {
		return nil, err
	}
	_, err = cli.ConfigRemove(rc.Ctx, rc.Param("id"), dockerclient.ConfigRemoveOptions{})
	return dockerengine.ActionResult{OK: err == nil}, dockerengine.DockerErr(err)
}
