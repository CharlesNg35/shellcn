package mongodb

import (
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func databaseCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Database", Fields: []plugin.Field{
		{Key: "name", Label: "Database name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: mongoNamePattern}}},
		{Key: "collection", Label: "First collection", Type: plugin.FieldText, Required: true, Help: "A database is created with its first collection.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: mongoNamePattern}}},
	}}}}
}

func collectionCreateSchema() *plugin.Schema {
	capped := plugin.Condition{AllOf: []plugin.Rule{{Field: "capped", Op: plugin.OpEq, Value: true}}}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Collection", Fields: []plugin.Field{
		{Key: "name", Label: "Collection name", Type: plugin.FieldText, Required: true, Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: mongoNamePattern}}},
		{Key: "capped", Label: "Capped", Type: plugin.FieldToggle, Default: false},
		{Key: "size", Label: "Max size bytes", Type: plugin.FieldNumber, Required: true, VisibleWhen: &capped, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}}},
	}}}}
}

func indexCreateSchema() *plugin.Schema {
	partialOnly := &plugin.Condition{AllOf: []plugin.Rule{{Field: "partial", Op: plugin.OpEq, Value: true}}}
	ttlOnly := &plugin.Condition{AllOf: []plugin.Rule{{Field: "ttl", Op: plugin.OpEq, Value: true}}}
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Index", Fields: []plugin.Field{
		{Key: "keys", Label: "Keys", Type: plugin.FieldMap, Required: true, KeyPlaceholder: "fieldName", AddLabel: "Add key", Item: &plugin.Field{Type: plugin.FieldSelect, Default: 1, Options: mongoIndexDirectionOptions()}},
		{Key: "name", Label: "Index name", Type: plugin.FieldText, Help: "Optional; derived from the keys when blank.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: mongoNamePattern}}},
		{Key: "unique", Label: "Unique", Type: plugin.FieldToggle},
		{Key: "sparse", Label: "Sparse", Type: plugin.FieldToggle},
		{Key: "hidden", Label: "Hidden", Type: plugin.FieldToggle},
		{Key: "ttl", Label: "TTL index", Type: plugin.FieldToggle},
		{Key: "expire_after_seconds", Label: "Expire after seconds", Type: plugin.FieldNumber, VisibleWhen: ttlOnly, Validators: []plugin.Validator{{Type: plugin.ValidatorMin, Value: 1}}},
		{Key: "partial", Label: "Partial index", Type: plugin.FieldToggle},
		{Key: "partial_filter", Label: "Partial filter", Type: plugin.FieldJSON, Default: map[string]any{}, VisibleWhen: partialOnly, Help: "MongoDB filter expression for indexed documents."},
	}}}}
}

func mongoIndexDirectionOptions() []plugin.Option {
	return []plugin.Option{
		{Label: "Ascending", Value: 1},
		{Label: "Descending", Value: -1},
		{Label: "Text", Value: "text"},
		{Label: "Hashed", Value: "hashed"},
		{Label: "2dsphere", Value: "2dsphere"},
	}
}

func documentCreateSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Document", Fields: []plugin.Field{
		{Key: "document", Label: "Document", Type: plugin.FieldJSON, Required: true, Help: "MongoDB Extended JSON document."},
	}}}}
}
