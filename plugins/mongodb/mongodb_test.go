package mongodb

import (
	"context"
	"errors"
	"testing"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestManifestRegistersAndStaysDirectOnly(t *testing.T) {
	p := New()
	m := p.Manifest()
	plugintest.ValidatePlugin(t, p)
	if m.Agent != nil {
		t.Fatal("MongoDB must not declare agent transport")
	}
	if len(m.SupportedTransports) != 1 || m.SupportedTransports[0] != plugin.TransportDirect {
		t.Fatalf("unexpected transports: %+v", m.SupportedTransports)
	}
	if !plugintest.CredentialKindSupported(m.Config, plugin.CredentialKindDBPassword) {
		t.Fatal("database password credential should support MongoDB")
	}
	if !plugintest.CredentialKindSupported(m.Config, plugin.CredentialKindTLSClientCert) {
		t.Fatal("TLS client certificate credential should support MongoDB")
	}
}

func TestCommandSafetyStopsBeforeMongo(t *testing.T) {
	_, err := executeCommandRequest(context.Background(), &Session{opts: optionsData{ReadOnly: true}}, "test", sqldb.QueryRequest{Query: `{"drop": "users"}`})
	if !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("expected read-only forbidden error, got %v", err)
	}
	_, err = executeCommandRequest(context.Background(), &Session{opts: optionsData{RequireConfirm: true}}, "test", sqldb.QueryRequest{Query: `{"insert": "users", "documents": [{"name": "ada"}]}`})
	var confirmErr confirmationError
	if !errors.As(err, &confirmErr) {
		t.Fatalf("expected confirmation error, got %v", err)
	}
}

func TestParseOptionsUsesTLSCredentialAsX509Auth(t *testing.T) {
	opts, err := parseOptions(plugin.ConnectConfig{Config: map[string]any{
		"host": "mongo.local",
		"auth": authClientCert,
	}, Credentials: plugin.NewResolvedCredentials(plugin.CredentialBinding{
		Field: authCertField,
		Credential: plugin.ResolvedCredential{Kind: plugin.CredentialKindTLSClientCert, Values: map[string]string{
			"subject":     "CN=app",
			"certificate": "cert-pem",
			"private_key": "key-pem",
		}},
	})})
	if err != nil {
		t.Fatalf("parse options: %v", err)
	}
	if opts.Username != "CN=app" || opts.Password != "" || opts.ClientCertificate != "cert-pem\nkey-pem" || opts.TLSMode != "require" || opts.AuthMechanism != "MONGODB-X509" || opts.AuthSource != "$external" {
		t.Fatalf("unexpected credential material: %+v", opts)
	}
}

func TestDocumentIDRoundTrip(t *testing.T) {
	id, err := encodeDocumentID("app", "users", "user-1")
	if err != nil {
		t.Fatalf("encode document id: %v", err)
	}
	database, collection, filter, err := documentFilter(id)
	if err != nil {
		t.Fatalf("decode document id: %v", err)
	}
	if database != "app" || collection != "users" || filter[0].Value != "user-1" {
		t.Fatalf("unexpected identity: %s %s %#v", database, collection, filter)
	}
}

func TestParseExtJSON(t *testing.T) {
	doc, err := parseExtJSON(`{"_id":{"$oid":"64b64c2f9f1b2c3d4e5f6789"},"name":"ada"}`)
	if err != nil {
		t.Fatalf("parse extended JSON: %v", err)
	}
	if doc["name"] != "ada" {
		t.Fatalf("unexpected document: %#v", doc)
	}
}

func TestDisplayValueFormatsBSONIDs(t *testing.T) {
	if got := displayValue("_id", map[string]any{"$oid": "64b64c2f9f1b2c3d4e5f6789"}); got != "64b64c2f9f1b2c3d4e5f6789" {
		t.Fatalf("object id display: got %#v", got)
	}
	uuidBytes := []any{32, 90, 17, 95, 100, 227, 74, 220, 141, 56, 74, 239, 117, 197, 139, 249}
	if got := displayValue("id", uuidBytes); got != "205a115f-64e3-4adc-8d38-4aef75c58bf9" {
		t.Fatalf("uuid byte display: got %#v", got)
	}
	if got, ok := displayValue("tags", uuidBytes).([]any); !ok || len(got) != len(uuidBytes) {
		t.Fatalf("non-id array should stay structured: got %#v", got)
	}
}

func TestDisplayValueUnwrapsExtendedJSONScalars(t *testing.T) {
	cases := map[string]struct {
		in   any
		want any
	}{
		"decimal": {map[string]any{"$numberDecimal": "1.01"}, "1.01"},
		"date":    {map[string]any{"$date": "2024-02-02T01:00:00Z"}, "2024-02-02T01:00:00Z"},
		"farDate": {map[string]any{"$date": map[string]any{"$numberLong": "-62198755200000"}}, "-62198755200000"},
		"oid":     {map[string]any{"$oid": "64b64c2f9f1b2c3d4e5f6789"}, "64b64c2f9f1b2c3d4e5f6789"},
		"long":    {map[string]any{"$numberLong": "9007199254740993"}, "9007199254740993"},
	}
	for name, c := range cases {
		if got := displayValue("balance", c.in); got != c.want {
			t.Errorf("%s: got %#v, want %#v", name, got, c.want)
		}
	}
	nested := displayValue("address", map[string]any{"city": "Zürich", "since": map[string]any{"$date": "2020-01-01T00:00:00Z"}})
	m, ok := nested.(map[string]any)
	if !ok || m["city"] != "Zürich" || m["since"] != "2020-01-01T00:00:00Z" {
		t.Fatalf("nested document should stay structured with unwrapped leaves: %#v", nested)
	}
}

func TestWhereDocumentTypesValues(t *testing.T) {
	doc, err := whereDocument([]plugin.ColumnFilter{
		{Field: "balance", Op: plugin.FilterGt, Value: "10"},
		{Field: "name", Op: plugin.FilterStarts, Value: "a.b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	and, ok := doc["$and"].([]any)
	if !ok || len(and) != 2 {
		t.Fatalf("doc = %#v", doc)
	}
	if gt := and[0].(bson.M)["balance"].(bson.M)["$gt"]; gt != int64(10) {
		t.Fatalf("gt value = %#v", gt)
	}
	if re := and[1].(bson.M)["name"].(bson.M)["$regex"]; re != `^a\.b` {
		t.Fatalf("regex = %#v", re)
	}
	if _, err := whereDocument([]plugin.ColumnFilter{{Field: "$where", Op: plugin.FilterEq, Value: "1"}}); err == nil {
		t.Fatal("operator field must be rejected")
	}
}

func TestInferColumnsUnionsFieldsInOrder(t *testing.T) {
	cols := inferColumns([]bson.D{
		{{Key: "_id", Value: bson.NewObjectID()}, {Key: "name", Value: "a"}, {Key: "note", Value: nil}},
		{{Key: "_id", Value: bson.NewObjectID()}, {Key: "balance", Value: bson.Decimal128{}}, {Key: "note", Value: "x"}, {Key: "at", Value: bson.DateTime(0)}},
	})
	want := []string{"_id", "name", "note", "balance", "at"}
	if len(cols) != len(want) {
		t.Fatalf("cols = %v", cols)
	}
	for i, c := range cols {
		if c["name"] != want[i] {
			t.Fatalf("col %d = %v", i, c["name"])
		}
	}
	if cols[2]["columnType"] != plugin.ColumnText || cols[3]["columnType"] != plugin.ColumnNumber || cols[4]["columnType"] != plugin.ColumnDateTime {
		t.Fatalf("types = %v", cols)
	}
}

func TestSortAndWhereRejectOperatorFields(t *testing.T) {
	for _, field := range []string{"$natural", "$where", "a.$b", "", "a..b"} {
		if _, err := sortDocument([]plugin.SortKey{{Field: field}}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("sort %q: err = %v", field, err)
		}
		if _, err := whereDocument([]plugin.ColumnFilter{{Field: field, Op: plugin.FilterEq, Value: "1"}}); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("where %q: err = %v", field, err)
		}
	}
	doc, err := sortDocument([]plugin.SortKey{{Field: "address.city", Desc: true}})
	if err != nil || len(doc) != 2 || doc[0].Key != "address.city" || doc[1].Key != "_id" {
		t.Fatalf("sort = %v, %v", doc, err)
	}
}

func TestInferColumnsLeavesMixedTypesUntyped(t *testing.T) {
	cols := inferColumns([]bson.D{
		{{Key: "_id", Value: "a"}, {Key: "value", Value: int32(1)}, {Key: "n", Value: nil}},
		{{Key: "_id", Value: "b"}, {Key: "value", Value: "two"}, {Key: "n", Value: int64(2)}},
		{{Key: "_id", Value: "c"}, {Key: "value", Value: int32(3)}, {Key: "n", Value: int32(3)}},
	})
	types := map[string]any{}
	for _, c := range cols {
		types[c["name"].(string)] = c["columnType"]
	}
	if types["value"] != plugin.ColumnType("") || types["n"] != plugin.ColumnNumber {
		t.Fatalf("types = %v", types)
	}
}

func TestIndexCreateKeysIsMapOfDirectionSelect(t *testing.T) {
	var schema *plugin.Schema
	for _, r := range New().Routes() {
		if r.ID == "mongodb.index.create" {
			schema = r.Input
		}
	}
	if schema == nil {
		t.Fatal("mongodb.index.create has no input schema")
		return
	}
	var field *plugin.Field
	for _, g := range schema.Groups {
		for i := range g.Fields {
			if g.Fields[i].Key == "keys" {
				field = &g.Fields[i]
			}
		}
	}
	if field == nil {
		t.Fatal("no keys field")
		return
	}
	if field.Type != plugin.FieldMap {
		t.Fatalf("keys is %q, want map", field.Type)
	}
	if field.Item == nil || field.Item.Type != plugin.FieldSelect {
		t.Fatalf("keys value item is not a select")
	}
	values := make([]any, 0, len(field.Item.Options))
	for _, o := range field.Item.Options {
		values = append(values, o.Value)
	}
	want := []any{1, -1, "text", "hashed", "2dsphere"}
	if len(values) != len(want) {
		t.Fatalf("keys select options = %#v, want %#v", values, want)
	}
	for i := range want {
		if values[i] != want[i] {
			t.Fatalf("keys select option %d = %#v (%T), want %#v", i, values[i], values[i], want[i])
		}
	}
}

func TestCollectionHasValidationTabAndIndexProperties(t *testing.T) {
	var collection plugin.ResourceType
	for _, res := range New().Manifest().Resources {
		if res.Kind == "collection" {
			collection = res
			break
		}
	}
	hasValidation := false
	for _, tab := range collection.Detail.Tabs {
		if tab.Key == "validation" {
			hasValidation = true
			if tab.Type != plugin.PanelObjectDetail || tab.Source == nil || tab.Source.RouteID != "mongodb.collection.validation" {
				t.Fatalf("validation tab is not backed by collection validation: %#v", tab)
			}
		}
	}
	if !hasValidation {
		t.Fatal("collection detail missing validation tab")
	}
	cols := map[string]bool{}
	for _, col := range indexColumns() {
		cols[col.Key] = true
	}
	for _, key := range []string{"type", "hidden", "ttl", "properties"} {
		if !cols[key] {
			t.Fatalf("index table missing %s column", key)
		}
	}
}

func TestDatabaseOverviewUsesGenericDashboard(t *testing.T) {
	m := New().Manifest()
	var overview plugin.Panel
	for _, res := range m.Resources {
		if res.Kind != "database" {
			continue
		}
		for _, tab := range res.Detail.Tabs {
			if tab.Key == "overview" {
				overview = tab
			}
		}
	}
	cfg, ok := overview.Config.(plugin.DashboardConfig)
	if overview.Type != plugin.PanelDashboard || !ok {
		t.Fatalf("database overview should be a generic dashboard: %#v", overview)
	}
	cells := map[string]plugin.Panel{}
	for _, cell := range cfg.Cells {
		cells[cell.Key] = cell
	}
	if cells["summary"].Type != plugin.PanelObjectDetail || cells["summary"].Source == nil || cells["summary"].Source.RouteID != "mongodb.database.overview" {
		t.Fatalf("summary cell should render database overview details: %#v", cells["summary"])
	}
	if cells["collections"].Type != plugin.PanelTable || cells["collections"].Source == nil || cells["collections"].Source.RouteID != "mongodb.collections.list" {
		t.Fatalf("collections cell should render live collection rows: %#v", cells["collections"])
	}
	if cells["operations"].Type != plugin.PanelTable || cells["operations"].Source == nil || cells["operations"].Source.RouteID != "mongodb.current_ops.list" {
		t.Fatalf("operations cell should render scoped current ops: %#v", cells["operations"])
	}
	if len(cells) != 3 {
		t.Fatalf("database overview cells = %#v", cells)
	}
}

func TestOperationalDashboardAndLiveRefreshAreManifestDriven(t *testing.T) {
	m := New().Manifest()
	streams := map[string]plugin.StreamKind{}
	for _, stream := range m.Streams {
		streams[stream.RouteID] = stream.Kind
	}
	if streams["mongodb.server.metrics"] != plugin.StreamMetrics {
		t.Fatalf("server metrics stream missing: %#v", streams)
	}
	if streams["mongodb.resource.watch"] != plugin.StreamResource {
		t.Fatalf("resource watch stream missing: %#v", streams)
	}

	var server, database, collection plugin.ResourceType
	for _, res := range m.Resources {
		switch res.Kind {
		case "server":
			server = res
		case "database":
			database = res
		case "collection":
			collection = res
		}
	}
	if server.Watch == nil || server.Watch.RouteID != "mongodb.resource.watch" || server.Detail.Header.StatusField != "status" {
		t.Fatalf("server resource should expose status and watch: %#v", server)
	}
	if database.Watch == nil || database.Watch.Params["kind"] != "database" {
		t.Fatalf("database resource watch mismatch: %#v", database.Watch)
	}
	if collection.Watch == nil || collection.Watch.Params["kind"] != "collection" || collection.Detail.Header.StatusField != "status" {
		t.Fatalf("collection resource should expose live status: %#v", collection)
	}

	serverCells := map[string]plugin.Panel{}
	serverOverview := server.Detail.Tabs[0]
	cfg, ok := serverOverview.Config.(plugin.DashboardConfig)
	if serverOverview.Type != plugin.PanelDashboard || !ok {
		t.Fatalf("server overview should be dashboard: %#v", serverOverview)
	}
	for _, cell := range cfg.Cells {
		serverCells[cell.Key] = cell
	}
	if serverCells["metrics"].Type != plugin.PanelMetrics || serverCells["metrics"].Source == nil || serverCells["metrics"].Source.RouteID != "mongodb.server.metrics" {
		t.Fatalf("server metrics cell mismatch: %#v", serverCells["metrics"])
	}
	if serverCells["health"].Type != plugin.PanelTable || serverCells["health"].Source == nil || serverCells["health"].Source.RouteID != "mongodb.health.list" {
		t.Fatalf("health cell mismatch: %#v", serverCells["health"])
	}

	tabConfigs := map[string]plugin.TableConfig{}
	for _, tab := range collection.Detail.Tabs {
		if cfg, ok := tab.Config.(plugin.TableConfig); ok {
			tabConfigs[tab.Key] = cfg
		}
	}
	if tabConfigs["documents"].RefreshIntervalMs == 0 {
		t.Fatalf("documents table should refresh live: %#v", tabConfigs["documents"])
	}
	if tabConfigs["indexes"].Watch == nil || tabConfigs["indexes"].Watch.Params["kind"] != "index" {
		t.Fatalf("indexes table should watch index rows: %#v", tabConfigs["indexes"])
	}
	if tabConfigs["operations"].RefreshIntervalMs == 0 {
		t.Fatalf("operations table should refresh live: %#v", tabConfigs["operations"])
	}
}

func TestIndexCreateAdvancedOptionsAreStateSpecific(t *testing.T) {
	schema := routeInputSchema(t, "mongodb.index.create")
	for _, key := range []string{"hidden", "ttl", "partial"} {
		field := requireRouteField(t, schema, key)
		if field.Type != plugin.FieldToggle {
			t.Fatalf("%s should be a toggle: %#v", key, field)
		}
	}
	ttl := requireRouteField(t, schema, "expire_after_seconds")
	if ttl.Type != plugin.FieldNumber || ttl.VisibleWhen == nil {
		t.Fatalf("TTL seconds should be a state-specific number field: %#v", ttl)
	}
	partial := requireRouteField(t, schema, "partial_filter")
	if partial.Type != plugin.FieldJSON || partial.VisibleWhen == nil {
		t.Fatalf("partial filter should be a state-specific JSON field: %#v", partial)
	}
}

func TestMongoNameFieldsValidateClientSide(t *testing.T) {
	for _, tc := range []struct {
		routeID string
		field   string
		valid   map[string]any
		invalid map[string]any
	}{
		{
			routeID: "mongodb.database.create",
			field:   "name",
			valid:   map[string]any{"name": "app", "collection": "users"},
			invalid: map[string]any{"name": "$cmd", "collection": "users"},
		},
		{
			routeID: "mongodb.collection.create",
			field:   "name",
			valid:   map[string]any{"name": "users"},
			invalid: map[string]any{"name": "bad/name"},
		},
		{
			routeID: "mongodb.index.create",
			field:   "name",
			valid:   map[string]any{"keys": map[string]any{"email": 1}, "name": "email_1"},
			invalid: map[string]any{"keys": map[string]any{"email": 1}, "name": `bad\name`},
		},
	} {
		schema := routeInputSchema(t, tc.routeID)
		field := requireRouteField(t, schema, tc.field)
		if len(field.Validators) == 0 {
			t.Fatalf("%s.%s should declare a validator", tc.routeID, tc.field)
		}
		if err := schema.ValidateValues(tc.valid, nil); err != nil {
			t.Fatalf("%s valid values rejected: %v", tc.routeID, err)
		}
		if err := schema.ValidateValues(tc.invalid, nil); !errors.Is(err, plugin.ErrInvalidInput) {
			t.Fatalf("%s invalid values accepted: %v", tc.routeID, err)
		}
	}
}

func TestCollectionCreateCappedSizeOnlyVisibleWhenCapped(t *testing.T) {
	schema := routeInputSchema(t, "mongodb.collection.create")
	visible := schema.VisibleValues(map[string]any{"name": "events", "capped": false}, nil)
	if _, ok := visible["size"]; ok {
		t.Fatal("capped collection size should be hidden unless capped is enabled")
	}
	if err := schema.ValidateValues(map[string]any{"name": "events", "capped": false}, nil); err != nil {
		t.Fatalf("uncapped collection should not require size: %v", err)
	}
	if err := schema.ValidateValues(map[string]any{"name": "events", "capped": true}, nil); !errors.Is(err, plugin.ErrInvalidInput) {
		t.Fatalf("capped collection without size should be invalid, got %v", err)
	}
}

func TestDocumentDetailOpensReadOnlyViewFirst(t *testing.T) {
	var document plugin.ResourceType
	for _, res := range New().Manifest().Resources {
		if res.Kind == "document" {
			document = res
		}
	}
	if document.Detail.DefaultTab != "document" {
		t.Fatalf("document default tab = %q, want read-only document", document.Detail.DefaultTab)
	}
}

func TestDestructiveResourceActionsNavigateAwayFromDeletedDetails(t *testing.T) {
	actions := map[string]plugin.Action{}
	for _, a := range New().Manifest().Actions {
		actions[a.ID] = a
	}
	for _, id := range []string{"mongodb.collection.drop", "mongodb.document.delete"} {
		action := actions[id]
		if !action.Confirm {
			t.Fatalf("%s must require confirmation", id)
		}
		if action.OnSuccess == nil || action.OnSuccess.Navigate != plugin.NavigateList {
			t.Fatalf("%s should navigate back to the list after success: %#v", id, action.OnSuccess)
		}
	}
}

func routeInputSchema(t *testing.T, routeID string) *plugin.Schema {
	t.Helper()
	for _, r := range New().Routes() {
		if r.ID == routeID {
			if r.Input == nil {
				t.Fatalf("%s has no input schema", routeID)
			}
			return r.Input
		}
	}
	t.Fatalf("route %s not found", routeID)
	return nil
}

func requireRouteField(t *testing.T, schema *plugin.Schema, key string) plugin.Field {
	t.Helper()
	for _, g := range schema.Groups {
		for _, field := range g.Fields {
			if field.Key == key {
				return field
			}
		}
	}
	t.Fatalf("schema missing %s", key)
	return plugin.Field{}
}
