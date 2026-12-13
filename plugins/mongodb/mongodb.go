// Package mongodb implements the MongoDB protocol plugin.
package mongodb

import (
	"context"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

const mongodbSvgIcon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 128 128"><path fill-rule="evenodd" clip-rule="evenodd" fill="#439934" d="M88.038 42.812c1.605 4.643 2.761 9.383 3.141 14.296.472 6.095.256 12.147-1.029 18.142-.035.165-.109.32-.164.48-.403.001-.814-.049-1.208.012-3.329.523-6.655 1.065-9.981 1.604-3.438.557-6.881 1.092-10.313 1.687-1.216.21-2.721-.041-3.212 1.641-.014.046-.154.054-.235.08l.166-10.051-.169-24.252 1.602-.275c2.62-.429 5.24-.864 7.862-1.281 3.129-.497 6.261-.98 9.392-1.465 1.381-.215 2.764-.412 4.148-.618z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#45A538" d="M61.729 110.054c-1.69-1.453-3.439-2.842-5.059-4.37-8.717-8.222-15.093-17.899-18.233-29.566-.865-3.211-1.442-6.474-1.627-9.792-.13-2.322-.318-4.665-.154-6.975.437-6.144 1.325-12.229 3.127-18.147l.099-.138c.175.233.427.439.516.702 1.759 5.18 3.505 10.364 5.242 15.551 5.458 16.3 10.909 32.604 16.376 48.9.107.318.384.579.583.866l-.87 2.969z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#46A037" d="M88.038 42.812c-1.384.206-2.768.403-4.149.616-3.131.485-6.263.968-9.392 1.465-2.622.417-5.242.852-7.862 1.281l-1.602.275-.012-1.045c-.053-.859-.144-1.717-.154-2.576-.069-5.478-.112-10.956-.18-16.434-.042-3.429-.105-6.857-.175-10.285-.043-2.13-.089-4.261-.185-6.388-.052-1.143-.236-2.28-.311-3.423-.042-.657.016-1.319.029-1.979.817 1.583 1.616 3.178 2.456 4.749 1.327 2.484 3.441 4.314 5.344 6.311 7.523 7.892 12.864 17.068 16.193 27.433z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#409433" d="M65.036 80.753c.081-.026.222-.034.235-.08.491-1.682 1.996-1.431 3.212-1.641 3.432-.594 6.875-1.13 10.313-1.687 3.326-.539 6.652-1.081 9.981-1.604.394-.062.805-.011 1.208-.012-.622 2.22-1.112 4.488-1.901 6.647-.896 2.449-1.98 4.839-3.131 7.182a49.142 49.142 0 01-6.353 9.763c-1.919 2.308-4.058 4.441-6.202 6.548-1.185 1.165-2.582 2.114-3.882 3.161l-.337-.23-1.214-1.038-1.256-2.753a41.402 41.402 0 01-1.394-9.838l.023-.561.171-2.426c.057-.828.133-1.655.168-2.485.129-2.982.241-5.964.359-8.946z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#4FAA41" d="M65.036 80.753c-.118 2.982-.23 5.964-.357 8.947-.035.83-.111 1.657-.168 2.485l-.765.289c-1.699-5.002-3.399-9.951-5.062-14.913-2.75-8.209-5.467-16.431-8.213-24.642a4498.887 4498.887 0 00-6.7-19.867c-.105-.31-.407-.552-.617-.826l4.896-9.002c.168.292.39.565.496.879a6167.476 6167.476 0 016.768 20.118c2.916 8.73 5.814 17.467 8.728 26.198.116.349.308.671.491 1.062l.67-.78-.167 10.052z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#4AA73C" d="M43.155 32.227c.21.274.511.516.617.826a4498.887 4498.887 0 016.7 19.867c2.746 8.211 5.463 16.433 8.213 24.642 1.662 4.961 3.362 9.911 5.062 14.913l.765-.289-.171 2.426-.155.559c-.266 2.656-.49 5.318-.814 7.968-.163 1.328-.509 2.632-.772 3.947-.198-.287-.476-.548-.583-.866-5.467-16.297-10.918-32.6-16.376-48.9a3888.972 3888.972 0 00-5.242-15.551c-.089-.263-.34-.469-.516-.702l3.272-8.84z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#57AE47" d="M65.202 70.702l-.67.78c-.183-.391-.375-.714-.491-1.062-2.913-8.731-5.812-17.468-8.728-26.198a6167.476 6167.476 0 00-6.768-20.118c-.105-.314-.327-.588-.496-.879l6.055-7.965c.191.255.463.482.562.769 1.681 4.921 3.347 9.848 5.003 14.778 1.547 4.604 3.071 9.215 4.636 13.813.105.308.47.526.714.786l.012 1.045c.058 8.082.115 16.167.171 24.251z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#60B24F" d="M65.021 45.404c-.244-.26-.609-.478-.714-.786-1.565-4.598-3.089-9.209-4.636-13.813-1.656-4.93-3.322-9.856-5.003-14.778-.099-.287-.371-.514-.562-.769 1.969-1.928 3.877-3.925 5.925-5.764 1.821-1.634 3.285-3.386 3.352-5.968.003-.107.059-.214.145-.514l.519 1.306c-.013.661-.072 1.322-.029 1.979.075 1.143.259 2.28.311 3.423.096 2.127.142 4.258.185 6.388.069 3.428.132 6.856.175 10.285.067 5.478.111 10.956.18 16.434.008.861.098 1.718.152 2.577z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#A9AA88" d="M62.598 107.085c.263-1.315.609-2.62.772-3.947.325-2.649.548-5.312.814-7.968l.066-.01.066.011a41.402 41.402 0 001.394 9.838c-.176.232-.425.439-.518.701-.727 2.05-1.412 4.116-2.143 6.166-.1.28-.378.498-.574.744l-.747-2.566.87-2.969z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#B6B598" d="M62.476 112.621c.196-.246.475-.464.574-.744.731-2.05 1.417-4.115 2.143-6.166.093-.262.341-.469.518-.701l1.255 2.754c-.248.352-.59.669-.728 1.061l-2.404 7.059c-.099.283-.437.483-.663.722l-.695-3.985z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#C2C1A7" d="M63.171 116.605c.227-.238.564-.439.663-.722l2.404-7.059c.137-.391.48-.709.728-1.061l1.215 1.037c-.587.58-.913 1.25-.717 2.097l-.369 1.208c-.168.207-.411.387-.494.624-.839 2.403-1.64 4.819-2.485 7.222-.107.305-.404.544-.614.812-.109-1.387-.22-2.771-.331-4.158z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#CECDB7" d="M63.503 120.763c.209-.269.506-.508.614-.812.845-2.402 1.646-4.818 2.485-7.222.083-.236.325-.417.494-.624l-.509 5.545c-.136.157-.333.294-.398.477-.575 1.614-1.117 3.24-1.694 4.854-.119.333-.347.627-.525.938-.158-.207-.441-.407-.454-.623-.051-.841-.016-1.688-.013-2.533z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#DBDAC7" d="M63.969 123.919c.178-.312.406-.606.525-.938.578-1.613 1.119-3.239 1.694-4.854.065-.183.263-.319.398-.477l.012 3.64-1.218 3.124-1.411-.495z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#EBE9DC" d="M65.38 124.415l1.218-3.124.251 3.696-1.469-.572z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#CECDB7" d="M67.464 110.898c-.196-.847.129-1.518.717-2.097l.337.23-1.054 1.867z"/><path fill-rule="evenodd" clip-rule="evenodd" fill="#4FAA41" d="M64.316 95.172l-.066-.011-.066.01.155-.559-.023.56z"/></svg>`

func (p *Plugin) Manifest() plugin.Manifest {
	return plugin.Manifest{
		APIVersion:          plugin.CurrentAPIVersion,
		Name:                protocolName,
		Version:             "0.1.0",
		Title:               "MongoDB",
		Description:         "MongoDB cockpit with databases, collections, documents, indexes, stats, and command console.",
		Icon:                plugin.Icon{Type: plugin.IconSVG, Value: mongodbSvgIcon},
		Category:            plugin.CategoryDatabases,
		Config:              configSchema(),
		Capabilities:        []plugin.Capability{"documents", "collections", "query_editor", "indexes"},
		SupportedTransports: []plugin.Transport{plugin.TransportDirect},
		Layout:              plugin.LayoutSidebarTree,
		Tree:                tree(),
		DefaultNode:         "overview",
		Resources:           resources(),
		Actions:             actions(),
		Streams: []plugin.Stream{
			{ID: "mongodb.command", Kind: plugin.StreamQuery, RouteID: "mongodb.command"},
			{ID: "mongodb.server.metrics", Kind: plugin.StreamMetrics, RouteID: "mongodb.server.metrics"},
			{ID: "mongodb.resource.watch", Kind: plugin.StreamResource, RouteID: "mongodb.resource.watch"},
		},
	}
}

func (p *Plugin) Routes() []plugin.Route { return routes() }

func (p *Plugin) Connect(ctx context.Context, cfg plugin.ConnectConfig) (plugin.Session, error) {
	return connect(ctx, cfg)
}

func tree() []plugin.TreeGroup {
	return []plugin.TreeGroup{
		{Key: "overview", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Ref: &plugin.ResourceIdentity{Kind: "server", Name: "MongoDB", UID: "server"}},
		{Key: "databases", Label: "Databases", Icon: plugin.Lucide("database"), Source: plugin.DataSource{RouteID: "mongodb.databases.tree"}, ResourceKind: "database"},
	}
}

func resources() []plugin.ResourceType {
	return []plugin.ResourceType{
		serverResource(),
		databaseResource(),
		collectionResource(),
		documentResource(),
	}
}

func serverResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "server", Title: "Server",
		List:    plugin.DataSource{RouteID: "mongodb.server.list"},
		Watch:   resourceWatch("server", nil),
		Columns: serverColumns(),
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "MongoDB", StatusField: "status", Severities: statusSeverities()},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("layout-dashboard"), Type: plugin.PanelDashboard, Config: serverOverviewDashboard()},
				{Key: "databases", Label: "Databases", Icon: plugin.Lucide("database"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.databases.list"}, Config: databasesTableConfig()},
				{Key: "operations", Label: "Operations", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.current_ops.list"}, Config: currentOpsTableConfig()},
				{Key: "console", Label: "Console", Icon: plugin.Lucide("terminal"), Type: plugin.PanelQueryEditor, Source: &plugin.DataSource{RouteID: "mongodb.command", Method: plugin.MethodWS}, Config: commandConfig("show dbs", "")},
			},
		},
	}
}

func databaseResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "database", Title: "Databases",
		List:  plugin.DataSource{RouteID: "mongodb.databases.list"},
		Watch: resourceWatch("database", nil),
		Columns: []plugin.Column{
			{Key: "name", Label: "Database", Sortable: true, Filterable: true},
			{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
			{Key: "empty", Label: "Empty", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		},
		Actions: plugin.ResourceActions{
			Toolbar: []string{"mongodb.database.create"},
			Row:     []string{"mongodb.database.drop"},
			Detail:  []string{"mongodb.collection.create", "mongodb.database.drop"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.name}"},
			Tabs: []plugin.Panel{
				{Key: "overview", Label: "Overview", Icon: plugin.Lucide("gauge"), Type: plugin.PanelDashboard, Config: databaseOverviewDashboard()},
				{Key: "collections", Label: "Collections", Icon: plugin.Lucide("folders"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.collections.list", Params: map[string]string{"database": "${resource.uid}"}}, Config: collectionsTableConfig([]string{"mongodb.collection.create"}, []string{"mongodb.collection.drop"}, "${resource.uid}")},
				{Key: "operations", Label: "Operations", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.current_ops.list", Params: map[string]string{"database": "${resource.uid}"}}, Config: currentOpsTableConfig()},
				{Key: "console", Label: "Console", Icon: plugin.Lucide("terminal"), Type: plugin.PanelQueryEditor, Source: &plugin.DataSource{RouteID: "mongodb.command", Method: plugin.MethodWS, Params: map[string]string{"database": "${resource.uid}"}}, Config: commandConfig("db.stats()", "${resource.uid}")},
			},
		},
	}
}

func collectionResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "collection", Title: "Collections",
		List:    plugin.DataSource{RouteID: "mongodb.collections.list"},
		Watch:   resourceWatch("collection", nil),
		Columns: collectionColumns(),
		Actions: plugin.ResourceActions{
			Row:    []string{"mongodb.collection.drop"},
			Detail: []string{"mongodb.collection.drop"},
		},
		Detail: plugin.DetailView{
			Header: plugin.HeaderSpec{Title: "${resource.namespace}.${resource.name}", StatusField: "status", Severities: statusSeverities()},
			Tabs: []plugin.Panel{
				{Key: "documents", Label: "Documents", Icon: plugin.Lucide("braces"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.documents.list", Params: collectionParams()}, Config: documentsTableConfig()},
				{Key: "indexes", Label: "Indexes", Icon: plugin.Lucide("list-tree"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.indexes.list", Params: collectionParams()}, Config: indexesTableConfig()},
				{Key: "operations", Label: "Operations", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.current_ops.list", Params: collectionParams()}, Config: currentOpsTableConfig()},
				{Key: "validation", Label: "Validation", Icon: plugin.Lucide("shield-check"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mongodb.collection.validation", Params: collectionParams()}, Config: collectionValidationDetailConfig()},
				{Key: "stats", Label: "Stats", Icon: plugin.Lucide("bar-chart-3"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mongodb.collection.stats", Params: collectionParams()}, Config: collectionStatsDetailConfig()},
				{Key: "console", Label: "Console", Icon: plugin.Lucide("terminal"), Type: plugin.PanelQueryEditor, Source: &plugin.DataSource{RouteID: "mongodb.command", Method: plugin.MethodWS, Params: map[string]string{"database": "${resource.namespace}"}}, Config: commandConfig(`db.getCollection("${resource.name}").find({}).limit(50)`, "${resource.namespace}")},
			},
		},
	}
}

func databaseOverviewDashboard() plugin.DashboardConfig {
	databaseParams := map[string]string{"database": "${resource.uid}"}
	return plugin.DashboardConfig{Cells: []plugin.Panel{
		{Key: "summary", Label: "Summary", Icon: plugin.Lucide("info"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mongodb.database.overview", Params: databaseParams}, Config: databaseOverviewDetailConfig(), Span: 2},
		{Key: "collections", Label: "Collections", Icon: plugin.Lucide("folders"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.collections.list", Params: databaseParams}, Config: collectionsTableConfig(nil, []string{"mongodb.collection.drop"}, "${resource.uid}"), Span: 2},
		{Key: "operations", Label: "Operations", Icon: plugin.Lucide("activity"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.current_ops.list", Params: databaseParams}, Config: currentOpsTableConfig(), Span: 2},
	}}
}

func serverOverviewDashboard() plugin.DashboardConfig {
	return plugin.DashboardConfig{Cells: []plugin.Panel{
		{Key: "status", Label: "Status", Icon: plugin.Lucide("server"), Type: plugin.PanelObjectDetail, Source: &plugin.DataSource{RouteID: "mongodb.server.status"}, Config: serverStatusDetailConfig(), Span: 2},
		{Key: "metrics", Label: "Traffic", Icon: plugin.Lucide("activity"), Type: plugin.PanelMetrics, Source: &plugin.DataSource{RouteID: "mongodb.server.metrics", Method: plugin.MethodWS}, Config: serverMetricsConfig(), Span: 2},
		{Key: "health", Label: "Health", Icon: plugin.Lucide("shield-check"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.health.list"}, Config: healthTableConfig(), Span: 2},
		{Key: "databases", Label: "Databases", Icon: plugin.Lucide("database"), Type: plugin.PanelTable, Source: &plugin.DataSource{RouteID: "mongodb.databases.list"}, Config: databasesTableConfig(), Span: 2},
	}}
}

func serverStatusDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		Watch: resourceWatch("server", nil),
		Sections: []plugin.ObjectDetailSection{
			{Title: "Server", Fields: []plugin.ObjectDetailField{
				{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Severities: statusSeverities()},
				{Key: "host", Label: "Host", Copy: true},
				{Key: "version", Label: "Version"},
				{Key: "process", Label: "Process"},
				{Key: "uptimeSeconds", Label: "Uptime", Type: plugin.ColumnDuration},
			}},
			{Title: "Connections", Fields: []plugin.ObjectDetailField{
				{Key: "connectionsCurrent", Label: "Current", Type: plugin.ColumnNumber},
				{Key: "connectionsAvailable", Label: "Available", Type: plugin.ColumnNumber},
				{Key: "connectionsPct", Label: "Used", Type: plugin.ColumnPercent, Usage: &plugin.UsageSpec{PercentKey: "connectionsPct", WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(90)}},
			}},
			{Title: "Replica Set", Fields: []plugin.ObjectDetailField{
				{Key: "replicaSet", Label: "Set"},
				{Key: "replicaState", Label: "State", Type: plugin.ColumnBadge, Severities: statusSeverities()},
			}},
		},
	}
}

func databaseOverviewDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Database", Fields: []plugin.ObjectDetailField{
				{Key: "db", Label: "Name", Copy: true},
				{Key: "collections", Label: "Collections", Type: plugin.ColumnNumber},
				{Key: "views", Label: "Views", Type: plugin.ColumnNumber},
				{Key: "objects", Label: "Objects", Type: plugin.ColumnNumber},
				{Key: "avgObjSize", Label: "Average object size", Type: plugin.ColumnBytes},
				{Key: "dataSize", Label: "Data size", Type: plugin.ColumnBytes},
				{Key: "storageSize", Label: "Storage size", Type: plugin.ColumnBytes},
				{Key: "indexes", Label: "Indexes", Type: plugin.ColumnNumber},
				{Key: "indexSize", Label: "Index size", Type: plugin.ColumnBytes},
			}},
		},
	}
}

func collectionStatsDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Collection", Fields: []plugin.ObjectDetailField{
				{Key: "ns", Label: "Namespace", Copy: true},
				{Key: "count", Label: "Documents", Type: plugin.ColumnNumber},
				{Key: "avgObjSize", Label: "Average object size", Type: plugin.ColumnBytes},
				{Key: "size", Label: "Data size", Type: plugin.ColumnBytes},
				{Key: "storageSize", Label: "Storage size", Type: plugin.ColumnBytes},
				{Key: "nindexes", Label: "Indexes", Type: plugin.ColumnNumber},
				{Key: "totalIndexSize", Label: "Index size", Type: plugin.ColumnBytes},
				{Key: "wiredTiger", Label: "WiredTiger", Type: plugin.ColumnJSON},
			}},
		},
	}
}

// The validation action is a setting, not a health state: "error" and "warn"
// name what MongoDB does with an invalid write.
var validationActionSeverities = map[string]plugin.Severity{
	"error": plugin.SeveritySecondary,
	"warn":  plugin.SeveritySecondary,
}

func collectionValidationDetailConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{
		RawToggle: true,
		Sections: []plugin.ObjectDetailSection{
			{Title: "Validation", Fields: []plugin.ObjectDetailField{
				{Key: "validationAction", Label: "Action", Type: plugin.ColumnBadge, Severities: validationActionSeverities},
				{Key: "validationLevel", Label: "Level", Type: plugin.ColumnBadge},
				{Key: "validator", Label: "Rules", Type: plugin.ColumnJSON},
			}},
		},
	}
}

func documentResource() plugin.ResourceType {
	return plugin.ResourceType{
		Kind: "document", Title: "Documents",
		List:    plugin.DataSource{RouteID: "mongodb.documents.list"},
		Actions: plugin.ResourceActions{Detail: []string{"mongodb.document.delete"}},
		Detail: plugin.DetailView{
			Header:     plugin.HeaderSpec{Title: "${resource.name}"},
			DefaultTab: "document",
			Tabs: []plugin.Panel{
				{Key: "document", Label: "Document", Icon: plugin.Lucide("braces"), Type: plugin.PanelDocument, Source: &plugin.DataSource{RouteID: "mongodb.document.read", Params: map[string]string{"id": "${resource.uid}"}}},
				{Key: "editor", Label: "Editor", Icon: plugin.Lucide("code"), Type: plugin.PanelCodeEditor, Source: &plugin.DataSource{RouteID: "mongodb.document.source", Params: map[string]string{"id": "${resource.uid}"}}, Config: plugin.CodeEditorConfig{Language: "json", SaveRouteID: "mongodb.document.update", SaveMethod: plugin.MethodPut, OriginalKey: "original", SaveParams: map[string]string{"id": "${resource.uid}"}}},
			},
		},
	}
}

func collectionParams() map[string]string {
	return map[string]string{"database": "${resource.namespace}", "collection": "${resource.name}"}
}

func resourceWatch(kind string, params map[string]string) *plugin.DataSource {
	if params == nil {
		params = map[string]string{}
	}
	out := map[string]string{"kind": kind}
	for key, value := range params {
		out[key] = value
	}
	return &plugin.DataSource{RouteID: "mongodb.resource.watch", Method: plugin.MethodWS, Params: out}
}

func databasesTableConfig() plugin.TableConfig {
	return plugin.TableConfig{Columns: databaseColumns(), EmptyText: "No databases.", Exportable: true, Watch: resourceWatch("database", nil)}
}

func collectionsTableConfig(actions, rowActions []string, database string) plugin.TableConfig {
	params := map[string]string{}
	if database != "" {
		params["database"] = database
	}
	return plugin.TableConfig{Columns: collectionColumns(), ActionIDs: actions, RowActionIDs: rowActions, EmptyText: "No collections.", Exportable: true, Watch: resourceWatch("collection", params)}
}

func documentsTableConfig() plugin.TableConfig {
	return plugin.TableConfig{ColumnsSource: &plugin.DataSource{RouteID: "mongodb.documents.columns", Params: collectionParams()}, Exportable: true, ActionIDs: []string{"mongodb.document.create"}, RowActionIDs: []string{"mongodb.document.delete"}, EmptyText: "No matching documents.", RefreshIntervalMs: 5000}
}

func indexesTableConfig() plugin.TableConfig {
	return plugin.TableConfig{Columns: indexColumns(), ActionIDs: []string{"mongodb.index.create"}, RowActionIDs: []string{"mongodb.index.drop"}, EmptyText: "No indexes.", Exportable: true, Watch: resourceWatch("index", collectionParams())}
}

func healthTableConfig() plugin.TableConfig {
	return plugin.TableConfig{Columns: healthColumns(), EmptyText: "No health findings.", Exportable: true, RefreshIntervalMs: 10000}
}

func currentOpsTableConfig() plugin.TableConfig {
	return plugin.TableConfig{Columns: currentOpColumns(), EmptyText: "No current operations.", Exportable: true, RefreshIntervalMs: 3000, DefaultSort: &plugin.SortKey{Field: "secsRunning", Desc: true}, RowClick: plugin.RowClickDetail}
}

// commandConfig is a mongosh-style console; raw command documents still work.
func commandConfig(initial, database string) plugin.QueryEditorConfig {
	cfg := plugin.QueryEditorConfig{
		Language:          "mongosh",
		Label:             "MongoDB shell",
		ExecuteLabel:      "Run",
		RunningLabel:      "Running...",
		EmptyText:         `Run a shell statement such as db.customers.find({ status: "active" }) to see results.`,
		InitialQuery:      initial,
		CompletionRouteID: "mongodb.completion",
		Exportable:        true,
		RunAtCursor:       true,
		Controls: []plugin.StreamControl{{
			Param: "database", Label: "Database",
			OptionsSource: &plugin.DataSource{RouteID: "mongodb.console.databases"},
		}},
	}
	if database != "" {
		cfg.CompletionParams = map[string]string{"database": database}
	}
	return cfg
}

func collectionColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Collection", Sortable: true, Filterable: true},
		{Key: "database", Label: "Database", Sortable: true, Filterable: true},
		{Key: "type", Label: "Type", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities()},
		{Key: "count", Label: "Documents", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
	}
}

func databaseColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Database", Sortable: true, Filterable: true},
		{Key: "size", Label: "Size", Type: plugin.ColumnBytes, Sortable: true, Filterable: true},
		{Key: "empty", Label: "Empty", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
	}
}

func serverColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "host", Label: "Host", Sortable: true, Filterable: true},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities()},
		{Key: "version", Label: "Version", Sortable: true, Filterable: true},
		{Key: "connectionsCurrent", Label: "Connections", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "uptimeSeconds", Label: "Uptime", Type: plugin.ColumnDuration, Sortable: true, Filterable: true},
	}
}

func indexColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "name", Label: "Index", Sortable: true, Filterable: true},
		{Key: "keys", Label: "Keys"},
		{Key: "type", Label: "Type", Sortable: true, Filterable: true},
		{Key: "unique", Label: "Unique", Type: plugin.ColumnBool},
		{Key: "sparse", Label: "Sparse", Type: plugin.ColumnBool},
		{Key: "hidden", Label: "Hidden", Type: plugin.ColumnBool},
		{Key: "ttl", Label: "TTL", Type: plugin.ColumnNumber},
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities()},
		{Key: "properties", Label: "Properties"},
	}
}

func healthColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "status", Label: "Status", Type: plugin.ColumnBadge, Sortable: true, Filterable: true, Severities: statusSeverities()},
		{Key: "target", Label: "Target", Sortable: true, Filterable: true},
		{Key: "message", Label: "Finding"},
		{Key: "recommendation", Label: "Recommendation"},
	}
}

func currentOpColumns() []plugin.Column {
	return []plugin.Column{
		{Key: "opid", Label: "Operation", Sortable: true, Filterable: true},
		{Key: "active", Label: "Active", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
		{Key: "secsRunning", Label: "Seconds", Type: plugin.ColumnNumber, Sortable: true, Filterable: true},
		{Key: "op", Label: "Op", Type: plugin.ColumnBadge, Sortable: true, Filterable: true},
		{Key: "namespace", Label: "Namespace", Sortable: true, Filterable: true},
		{Key: "client", Label: "Client", Sortable: true, Filterable: true},
		{Key: "appName", Label: "App", Sortable: true, Filterable: true},
		{Key: "waitingForLock", Label: "Waiting lock", Type: plugin.ColumnBool, Sortable: true, Filterable: true},
	}
}

func serverMetricsConfig() plugin.MetricsConfig {
	return plugin.MetricsConfig{
		Stats: []plugin.MetricStat{
			{Key: "connectionsCurrent", Label: "Connections"},
			{Key: "ops_commandRate", Label: "Commands/s"},
			{Key: "networkRequests", Label: "Requests"},
		},
		Gauges: []plugin.MetricGauge{
			{Key: "connectionsPct", Label: "Connections", Unit: "%", Max: 100, WarnAt: plugin.Threshold(80), CriticalAt: plugin.Threshold(90)},
		},
		Series: []plugin.MetricSeries{
			{Key: "ops_queryRate", Label: "Queries/s"},
			{Key: "ops_insertRate", Label: "Inserts/s"},
			{Key: "ops_updateRate", Label: "Updates/s"},
			{Key: "ops_deleteRate", Label: "Deletes/s"},
			{Key: "networkInRate", Label: "Network in", Unit: "bytes/s"},
			{Key: "networkOutRate", Label: "Network out", Unit: "bytes/s"},
		},
	}
}

func statusSeverities() map[string]plugin.Severity {
	return map[string]plugin.Severity{
		"healthy":  plugin.SeveritySuccess,
		"ready":    plugin.SeveritySuccess,
		"primary":  plugin.SeverityInfo,
		"hidden":   plugin.SeverityWarn,
		"ok":       plugin.SeveritySuccess,
		"warn":     plugin.SeverityWarn,
		"warning":  plugin.SeverityWarn,
		"critical": plugin.SeverityDanger,
		"error":    plugin.SeverityDanger,
	}
}

func actions() []plugin.Action {
	return []plugin.Action{
		{ID: "mongodb.database.create", Label: "Create database", Icon: plugin.Lucide("plus"), RouteID: "mongodb.database.create"},
		{ID: "mongodb.database.drop", Label: "Drop database", Icon: plugin.Lucide("trash-2"), RouteID: "mongodb.database.drop", Params: map[string]string{"database": "${resource.uid}"}, Target: "${resource.name}", ConfirmPhrase: "${resource.name}", Confirm: true, ConfirmText: "Every collection, document and index in it is permanently deleted.", OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, EnabledWhen: notSystemDatabase()},
		{ID: "mongodb.collection.create", Label: "Create collection", Icon: plugin.Lucide("plus"), RouteID: "mongodb.collection.create", Params: map[string]string{"database": "${resource.uid}"}, OnSuccess: &plugin.ActionSuccess{SelectTab: "collections"}},
		{ID: "mongodb.index.create", Label: "Create index", Icon: plugin.Lucide("plus"), RouteID: "mongodb.index.create", Params: collectionParams(), OnSuccess: &plugin.ActionSuccess{SelectTab: "indexes"}},
		{ID: "mongodb.index.drop", Label: "Drop index", Icon: plugin.Lucide("trash-2"), RouteID: "mongodb.index.drop", Params: map[string]string{"database": "${record.database}", "collection": "${record.collection}", "name": "${record.name}"}, Confirm: true, OnSuccess: &plugin.ActionSuccess{SelectTab: "indexes"}, Bulk: true, Noun: &plugin.Noun{One: "index", Other: "indexes"}},
		{ID: "mongodb.collection.drop", Label: "Drop collection", Icon: plugin.Lucide("trash-2"), RouteID: "mongodb.collection.drop", Params: collectionParams(), Confirm: true, ConfirmText: "All documents are permanently deleted.", OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "collection", Other: "collections"}},
		{ID: "mongodb.document.create", Label: "Create document", Icon: plugin.Lucide("plus"), RouteID: "mongodb.document.create", Params: collectionParams(), Open: plugin.OpenDialog, Panel: plugin.PanelCodeEditor, Config: plugin.CodeEditorConfig{Language: "json", InitialContent: "{\n  \"name\": \"value\"\n}", SaveRouteID: "mongodb.document.create", SaveMethod: plugin.MethodPost, SaveParams: collectionParams(), SaveBodyKey: "document"}, OnSuccess: &plugin.ActionSuccess{SelectTab: "documents"}},
		{ID: "mongodb.document.delete", Label: "Delete document", Icon: plugin.Lucide("trash"), RouteID: "mongodb.document.delete", Params: map[string]string{"id": "${resource.uid}"}, Confirm: true, OnSuccess: &plugin.ActionSuccess{Navigate: plugin.NavigateList}, Bulk: true, Noun: &plugin.Noun{One: "document", Other: "documents"}},
	}
}

// notSystemDatabase keeps admin, config and local out of reach of a drop.
func notSystemDatabase() *plugin.Condition {
	return &plugin.Condition{AllOf: []plugin.Rule{
		{Field: "name", Op: plugin.OpNeq, Value: "admin"},
		{Field: "name", Op: plugin.OpNeq, Value: "config"},
		{Field: "name", Op: plugin.OpNeq, Value: "local"},
	}}
}
