// Package ldap implements the LDAP directory protocol plugin.
package ldap

import (
	"context"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

const ldapIconSvg = `<svg xmlns="http://www.w3.org/2000/svg" xml:space="preserve" viewBox="0 0 512 512"><path d="M412.3 395.8h-238l119-206.1zm3.6-28.2H512L390.5 159.8l-47.6 81.3zm-199.5-79.2 45.1-78.1-55-94.1-45 77zm-10 17.3-72.5-125.6-12.4-21.1L0 366.8h171.1z" style="fill:#cb2026"/></svg>`

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:          plugin.CurrentAPIVersion,
		Name:                protocolName,
		Version:             "0.1.0",
		Title:               "LDAP",
		Description:         "Directory browser: navigate the DIT, edit attributes value by value against the server schema, manage object classes, group members and passwords, import and export LDIF, and run subtree searches.",
		Icon:                plugin.Icon{Type: plugin.IconSVG, Value: ldapIconSvg},
		Category:            plugin.CategorySecurity,
		Config:              configSchema(),
		Capabilities:        []plugin.Capability{"directory", "search", "data_grid", "ldif"},
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Layout:              plugin.LayoutSidebarTree,
		Tree:                tree(),
		DefaultNode:         "directory",
		Resources:           resources(),
		Actions:             actions(),
	}
}

func (p *Plugin) Routes() []plugin.Route { return routes() }

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return connect(ctx, cfg)
}

func tree() []plugin.TreeGroup {
	return []plugin.TreeGroup{
		{Key: "directory", Label: "Directory", Icon: plugin.Lucide("folder-tree"), Source: plugin.DataSource{RouteID: "ldap.tree.root"}, ResourceKind: "entry"},
	}
}

func resources() []plugin.ResourceType {
	return []plugin.ResourceType{entryResource()}
}

func entryResource() plugin.ResourceType {
	dnParams := map[string]string{"dn": "${resource.uid}"}
	return plugin.ResourceType{
		Kind: "entry", Title: "Entries",
		List:    plugin.DataSource{RouteID: "ldap.entries.search"},
		Columns: entryColumns(),
		Actions: plugin.ResourceActions{
			Row:    []string{"ldap.entry.delete"},
			Detail: []string{"ldap.entry.add", "ldap.entry.rename", "ldap.entry.objectclass.add", "ldap.entry.member.add", "ldap.entry.password", "ldap.ldif.export", "ldap.ldif.import", "ldap.entry.delete", "ldap.entry.delete_subtree"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}", StatusField: "entryType", Severities: map[string]plugin.Severity{
				"domain": plugin.SeverityInfo, "container": plugin.SeverityInfo,
				"group": plugin.SeveritySuccess, "person": plugin.SeveritySecondary,
				"computer": plugin.SeverityWarn, "entry": plugin.SeveritySecondary,
			}},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "ldap.entry.overview", Params: dnParams}, Config: entryOverviewConfig()},
				{Key: "attributes", Label: "Attributes", Icon: plugin.Lucide("table"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "ldap.entry.attributes", Params: dnParams}, Config: attributeGridConfig(dnParams)},
				{Key: "children", Label: "Children", Icon: plugin.Lucide("folder-tree"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "ldap.entry.children", Params: dnParams}, Config: plugin.TableConfig{Columns: entryColumns(), RowActionIDs: []string{"ldap.entry.delete"}, EmptyText: "No child entries.", Exportable: true, RowClick: plugin.RowClickNavigate}},
				{Key: "subtree", Label: "Subtree search", Icon: plugin.Lucide("search"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "ldap.entries.search", Params: map[string]string{"base": "${resource.uid}"}}, Config: plugin.TableConfig{Columns: entryColumns(), DefaultSort: &plugin.SortKey{Field: "dn"}, EmptyText: "No matching entries. Use the table search box for a name fragment or LDAP filter.", Exportable: true, RowClick: plugin.RowClickNavigate}},
				{Key: "members", Label: "Members", Icon: plugin.Lucide("users"), Type: plugin.PanelTable, VisibleWhen: isGroup, Source: &plugin.DataSource{RouteID: "ldap.entry.members", Params: dnParams}, Config: membersTableConfig()},
				{Key: "member_of", Label: "Member of", Icon: plugin.Lucide("users-round"), Type: plugin.PanelTable, VisibleWhen: canBeMember, Source: &plugin.DataSource{RouteID: "ldap.entry.member_of", Params: dnParams}, Config: plugin.TableConfig{Columns: entryColumns(), EmptyText: "Not a member of any group.", RowClick: plugin.RowClickNavigate}},
				{Key: "server", Label: "Server", Icon: plugin.Lucide("server"), Type: plugin.PanelObjectDetail, VisibleWhen: isBase, Source: &plugin.DataSource{RouteID: "ldap.server.info"}, Config: serverInfoConfig()},
				{Key: "ldif", Label: "LDIF", Icon: plugin.Lucide("file-text"), Type: plugin.PanelDocument, Source: &plugin.DataSource{RouteID: "ldap.entry.ldif", Params: dnParams}, Config: plugin.DocumentConfig{ContentField: "definition", Language: "ldif"}},
			},
		},
	}
}

var (
	isGroup     = &plugin.Condition{AllOf: []plugin.Rule{{Field: "entryType", Op: plugin.OpEq, Value: "group"}}}
	canBeMember = &plugin.Condition{AllOf: []plugin.Rule{{Field: "entryType", Op: plugin.OpIn, Value: []string{"person", "group", "computer"}}}}
	isPerson    = &plugin.Condition{AllOf: []plugin.Rule{{Field: "entryType", Op: plugin.OpIn, Value: []string{"person", "computer"}}}}
	isBase      = &plugin.Condition{AllOf: []plugin.Rule{{Field: "isBase", Op: plugin.OpEq, Value: true}}}
)

func membersTableConfig() plugin.TableConfig {
	return plugin.TableConfig{
		Columns: []plugin.Column{
			{Key: "name", Label: "Member", Sortable: true, Filterable: true},
			{Key: "member", Label: "DN or uid", Sortable: true, Filterable: true},
			{Key: "attribute", Label: "Stored in", Sortable: true, Filterable: true},
		},
		RowActionIDs: []string{"ldap.entry.member.remove"},
		EmptyText:    "No members. Use Add member to add one.",
		Exportable:   true,
	}
}

func entryOverviewConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Sections: []plugin.ObjectDetailSection{
			{Title: "Identity", Fields: []plugin.ObjectDetailField{
				{Key: "name", Label: "RDN", Copy: true},
				{Key: "dn", Label: "DN", Copy: true},
				{Key: "parent", Label: "Parent DN", Copy: true},
				{Key: "entryType", Label: "Type", Type: plugin.ColumnBadge, Severities: map[string]plugin.Severity{
					"domain": plugin.SeverityInfo, "container": plugin.SeverityInfo,
					"group": plugin.SeveritySuccess, "person": plugin.SeveritySecondary,
					"computer": plugin.SeverityWarn, "entry": plugin.SeveritySecondary,
				}},
			}},
			{Title: "Directory", Fields: []plugin.ObjectDetailField{
				{Key: "objectClass", Label: "Object classes"},
				{Key: "attributeCount", Label: "Attributes", Type: plugin.ColumnNumber},
				{Key: "hasChildren", Label: "Has children", Type: plugin.ColumnBool},
				{Key: "readOnly", Label: "Read-only", Type: plugin.ColumnBool},
			}},
		},
		RawToggle: true,
	}
}

func attributeGridConfig(dnParams map[string]string) plugin.TableConfig {
	return plugin.TableConfig{
		Columns:     attributeColumns(),
		Editable:    true,
		StagedEdits: true,
		Exportable:  true,
		RowKey:      []string{"attribute", "raw"},
		EmptyText:   "No attributes.",
		Insert:      &plugin.DataSource{RouteID: "ldap.entry.attr.add", Method: plugin.MethodPost, Params: dnParams},
		Update:      &plugin.DataSource{RouteID: "ldap.entry.attr.update", Method: plugin.MethodPatch, Params: dnParams},
		Delete:      &plugin.DataSource{RouteID: "ldap.entry.attr.delete", Method: plugin.MethodDelete, Params: dnParams},
	}
}

func entryColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "icon", Label: "", Type: plugin.ColumnIcon, Width: "3rem"},
		{Key: "name", Label: "RDN", Sortable: true, Filterable: true},
		{Key: "dn", Label: "DN", Sortable: true, Filterable: true},
		{Key: "parent", Label: "Parent DN", Sortable: true, Filterable: true},
		{Key: "entryType", Label: "Type", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: map[string]plugin.Severity{
			"domain": plugin.SeverityInfo, "container": plugin.SeverityInfo,
			"group": plugin.SeveritySuccess, "person": plugin.SeveritySecondary,
			"computer": plugin.SeverityWarn, "entry": plugin.SeveritySecondary,
		}},
		{Key: "hasChildren", Label: "Children", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "objectClass", Label: "Object class"},
	}
}

func attributeColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "attribute", Label: "Attribute", Sortable: true, Filterable: true, ReadOnly: true},
		{Key: "value", Label: "Value", Editable: true, Editor: plugin.ColumnEditorText, Filterable: true},
		{Key: "syntax", Label: "Syntax", ReadOnly: true, Filterable: true},
		{Key: "required", Label: "Required", Type: plugin.ColumnBool, ReadOnly: true, Filterable: true},
		{Key: "single", Label: "Single-valued", Type: plugin.ColumnBool, ReadOnly: true},
	}
}

func actions() []plugin.Action {
	writable := plugin.Rule{Field: "readOnly", Op: plugin.OpNeq, Value: true}
	when := func(rules ...plugin.Rule) *plugin.Condition {
		return &plugin.Condition{AllOf: append([]plugin.Rule{writable}, rules...)}
	}
	dn := map[string]string{"dn": "${resource.uid}"}
	return []plugin.Action{
		{ID: "ldap.entry.add", Label: "Add child entry", Icon: plugin.Lucide("plus"), RouteID: "ldap.entry.add", Params: map[string]string{"parent": "${resource.uid}"}, EnabledWhen: when(), OnSuccess: &plugin.ActionSuccess{SelectTab: "children"}},
		{ID: "ldap.entry.rename", Label: "Rename or move", Icon: plugin.Lucide("pencil"), RouteID: "ldap.entry.rename", Params: dn, Confirm: true, ConfirmText: "Rename or move this entry? Existing references to its DN may need to be updated.", SuccessText: "Entry renamed or moved", EnabledWhen: when()},
		{ID: "ldap.entry.objectclass.add", Label: "Add object class", Icon: plugin.Lucide("layers"), RouteID: "ldap.entry.objectclass.add", Params: dn, EnabledWhen: when(), OnSuccess: &plugin.ActionSuccess{SelectTab: "attributes"}},
		{ID: "ldap.entry.member.add", Label: "Add member", Icon: plugin.Lucide("user-plus"), RouteID: "ldap.entry.member.add", Params: dn, EnabledWhen: when(), VisibleWhen: isGroup, OnSuccess: &plugin.ActionSuccess{SelectTab: "members"}},
		{ID: "ldap.entry.member.remove", Label: "Remove member", Icon: plugin.Lucide("user-minus"), RouteID: "ldap.entry.member.remove", Params: map[string]string{"dn": "${resource.uid}", "member": "${record.member}", "attribute": "${record.attribute}"}, Target: "${record.name}", Confirm: true, ConfirmText: "The members lose whatever access this group grants.", ConfirmTextOne: "The member loses whatever access this group grants.", Bulk: true, Noun: &plugin.Noun{One: "member", Other: "members"}, EnabledWhen: when()},
		{ID: "ldap.entry.password", Label: "Set password", Icon: plugin.Lucide("key-round"), RouteID: "ldap.entry.password", Params: dn, EnabledWhen: when(), VisibleWhen: isPerson},
		{ID: "ldap.ldif.export", Label: "Export LDIF", Icon: plugin.Lucide("download"), RouteID: "ldap.ldif.export", Open: plugin.OpenURL, Params: dn},
		{ID: "ldap.ldif.import", Label: "Import LDIF", Icon: plugin.Lucide("upload"), RouteID: "ldap.ldif.import", Confirm: true, ConfirmText: "The records are applied to the directory as written, including any deletes and renames. Every record is checked first; nothing is applied if one is invalid or not permitted, and applying stops at the first record the server refuses.", EnabledWhen: when(), OnSuccess: &plugin.ActionSuccess{SelectTab: "children"}},
		{ID: "ldap.entry.delete", Label: "Delete entry", Icon: plugin.Lucide("trash-2"), RouteID: "ldap.entry.delete", Params: dn, Confirm: true, ConfirmText: "Entries are permanently removed from the directory.", ConfirmTextOne: "The entry is permanently removed from the directory.", EnabledWhen: when(), OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "entry", Other: "entries"}},
		{ID: "ldap.entry.delete_subtree", Label: "Delete subtree", Icon: plugin.Lucide("trash"), RouteID: "ldap.entry.delete_subtree", Params: dn, Confirm: true, ConfirmText: "This entry and every entry below it are permanently removed from the directory.", EnabledWhen: when(plugin.Rule{Field: "hasChildren", Op: plugin.OpEq, Value: true}, plugin.Rule{Field: "isBase", Op: plugin.OpNeq, Value: true}), OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}},
	}
}
