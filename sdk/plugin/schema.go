package plugin

import "strings"

// FieldType enumerates the input widgets a config field can render as.
type FieldType string

const (
	FieldText   FieldType = "text"
	FieldEmail  FieldType = "email"
	FieldURL    FieldType = "url"
	FieldTel    FieldType = "tel"
	FieldNumber FieldType = "number"
	// FieldDecimal holds a number as its exact text, for values a float would
	// round (bigint, numeric). It accepts a JSON number or numeric text.
	FieldDecimal       FieldType = "decimal"
	FieldStepper       FieldType = "stepper"
	FieldSlider        FieldType = "slider"
	FieldPassword      FieldType = "password"
	FieldSelect        FieldType = "select"
	FieldRadio         FieldType = "radio"
	FieldMultiSelect   FieldType = "multiselect"
	FieldFile          FieldType = "file"
	FieldToggle        FieldType = "toggle"
	FieldTextarea      FieldType = "textarea"
	FieldJSON          FieldType = "json"
	FieldDuration      FieldType = "duration"
	FieldCredentialRef FieldType = "credential_ref"
	// FieldObject nests Fields; FieldArray repeats Item.
	FieldObject FieldType = "object"
	FieldArray  FieldType = "array"
	// FieldAutocomplete is free text with Options/OptionsSource suggestions.
	FieldAutocomplete FieldType = "autocomplete"
	// FieldMap is repeatable key/value rows whose value type is Item.
	FieldMap FieldType = "map"
)

const (
	SchemaContextTransport = "$transport"
	SchemaContextProtocol  = "$protocol"
)

// CredentialKind tags the type of secret material a reusable credential holds.
type CredentialKind string

const (
	CredentialKindSSHPrivateKey  CredentialKind = "ssh_private_key"
	CredentialKindSSHPassword    CredentialKind = "ssh_password"
	CredentialKindTLSClientCert  CredentialKind = "tls_client_cert"
	CredentialKindDBPassword     CredentialKind = "db_password"
	CredentialKindAPIToken       CredentialKind = "api_token"
	CredentialKindCloudAccessKey CredentialKind = "cloud_access_key"
	CredentialKindBasicAuth      CredentialKind = "basic_auth"
	CredentialKindBearerToken    CredentialKind = "bearer_token"
	// CredentialKindContainerRegistry is a login to an OCI/Docker registry.
	CredentialKindContainerRegistry CredentialKind = "container_registry"
)

// Operator is the comparison used by a structured visibility Rule.
type Operator string

const (
	OpEq       Operator = "eq"
	OpNeq      Operator = "neq"
	OpIn       Operator = "in"
	OpNin      Operator = "nin"
	OpEmpty    Operator = "empty"
	OpNotEmpty Operator = "notEmpty"
	OpGt       Operator = "gt"
	OpLt       Operator = "lt"
	OpGte      Operator = "gte"
	OpLte      Operator = "lte"
	OpContains Operator = "contains"
)

// ValidatorType is the kind of server-side check applied to a field value.
type ValidatorType string

const (
	ValidatorMin   ValidatorType = "min"
	ValidatorMax   ValidatorType = "max"
	ValidatorRegex ValidatorType = "regex"
	ValidatorOneOf ValidatorType = "oneOf"
)

type Option struct {
	Label string `json:"label"`
	Value any    `json:"value"`
}

// CredentialSelector constrains which reusable credentials a credential_ref
// field accepts. Use separate credential_ref fields for alternative credential
// types. The field stores only the chosen credential id, never a value.
type CredentialSelector struct {
	Kind      CredentialKind `json:"kind"`
	Protocols []string       `json:"protocols,omitempty"`
	// Multiple lets the field hold several credentials of the kind, stored as
	// a list of ids; ConnectConfig.CredentialsFor returns them all.
	Multiple bool `json:"multiple,omitempty"`
}

type Rule struct {
	Field string   `json:"field"`
	Op    Operator `json:"op"`
	Value any      `json:"value,omitempty"`
}

// Condition is a structured visibility predicate. AllOf/AnyOf hold leaf rules;
// All/Any/Not nest sub-conditions so arbitrary boolean logic composes, e.g.
// "(A and B) or (C and not D)".
type Condition struct {
	AllOf []Rule      `json:"allOf,omitempty"`
	AnyOf []Rule      `json:"anyOf,omitempty"`
	All   []Condition `json:"all,omitempty"`
	Any   []Condition `json:"any,omitempty"`
	Not   *Condition  `json:"not,omitempty"`
}

type Validator struct {
	Type    ValidatorType `json:"type"`
	Value   any           `json:"value,omitempty"`
	Message string        `json:"message,omitempty"`
}

type Field struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Type     FieldType `json:"type"`
	Required bool      `json:"required,omitempty"`
	Secret   bool      `json:"secret,omitempty"`
	// Public is mainly for credential-kind fields: safe non-secret values that
	// may be returned in credential lists and selectors.
	Public bool `json:"public,omitempty"`
	// Default is a UI hint. In action forms, string defaults may reference
	// the active resource with ${resource.uid} or ${resource.name}.
	Default     any      `json:"default,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Help        string   `json:"help,omitempty"`
	Options     []Option `json:"options,omitempty"`
	// OptionsSource populates choices from a route at form-open time.
	OptionsSource *DataSource `json:"optionsSource,omitempty"`
	// OptionValue/OptionLabel name the source row keys used as an option's
	// value and label; they default to value|name|key and label|name.
	OptionValue string      `json:"optionValue,omitempty"`
	OptionLabel string      `json:"optionLabel,omitempty"`
	Probe       *FieldProbe `json:"probe,omitempty"`
	// Pin marks a top-level, non-secret text field that stores a server
	// identity the user accepts from a trust challenge (UntrustedError); a
	// challenge may only write to such a field, through its validators.
	Pin         bool                `json:"pin,omitempty"`
	Credential  *CredentialSelector `json:"credential,omitempty"`
	VisibleWhen *Condition          `json:"visibleWhen,omitempty"`
	Validators  []Validator         `json:"validators,omitempty"`
	// Step is the increment for number/slider inputs.
	Step any `json:"step,omitempty"`

	// Composite fields: Fields holds object fields; Item describes array items.
	Fields    []Field `json:"fields,omitempty"`
	Item      *Field  `json:"item,omitempty"`
	MinItems  int     `json:"minItems,omitempty"`
	MaxItems  int     `json:"maxItems,omitempty"`
	ItemLabel string  `json:"itemLabel,omitempty"`
	AddLabel  string  `json:"addLabel,omitempty"`
	// Layout "table" shows an array of objects as one row per item with its
	// fields in columns, like a database tool's column editor, instead of a
	// stacked form per item. The item's fields must all be single-line.
	Layout FieldLayout `json:"layout,omitempty"`
	// KeyLabel/KeyPlaceholder label the key input of a map field.
	KeyLabel       string `json:"keyLabel,omitempty"`
	KeyPlaceholder string `json:"keyPlaceholder,omitempty"`
}

// FieldLayout arranges a composite field's items.
type FieldLayout string

// FieldLayoutTable renders array items as rows of a compact table.
const FieldLayoutTable FieldLayout = "table"

// tableCellTypes are the field types that fit one table cell.
var tableCellTypes = map[FieldType]bool{
	FieldText: true, FieldEmail: true, FieldURL: true, FieldTel: true, FieldNumber: true,
	FieldStepper: true, FieldPassword: true, FieldSelect: true, FieldToggle: true,
	FieldDuration: true, FieldAutocomplete: true,
}

type Group struct {
	Name   string  `json:"name"`
	Fields []Field `json:"fields"`
	// Collapsed folds the group under its name until opened, for optional
	// settings most connections leave alone ("Advanced"). A field in it that
	// fails validation opens it.
	Collapsed bool `json:"collapsed,omitempty"`
}

// Schema is the connection config form: ordered groups of typed fields.
type Schema struct {
	Groups []Group `json:"groups"`
}

// NoInput is the Input of a route that takes no body: with it declared the
// core rejects any body field, where a route without Input accepts them.
func NoInput() *Schema { return &Schema{Groups: []Group{}} }

// HasFields reports whether the schema declares any field.
func (s *Schema) HasFields() bool {
	if s == nil {
		return false
	}
	for _, g := range s.Groups {
		if len(g.Fields) > 0 {
			return true
		}
	}
	return false
}

// Defaults returns the manifest-declared default values keyed by field.
func (s Schema) Defaults() map[string]any {
	out := map[string]any{}
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			if field.Default != nil {
				out[field.Key] = field.Default
			}
		}
	}
	return out
}

// ValuesWithDefaults returns a copy of values with missing schema defaults
// filled in. Explicit false/zero/empty values are preserved.
func (s Schema) ValuesWithDefaults(values map[string]any) map[string]any {
	out := s.Defaults()
	for key, value := range values {
		out[key] = value
	}
	return out
}

// RequestValues is what a handler effectively reads for a request body, as
// the browser's form would send it: the values given, where null (and "" for
// a field with a default) counts as absent; then the defaults of top-level
// fields the form shows (a default templated on ${...} only resolves in the
// browser and is skipped); then absent toggles as false, which is how a
// handler reads them. Criticality is evaluated on it, so a caller that omits
// or nulls a field cannot skip the gate the field's default would trip.
func (s *Schema) RequestValues(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		if value != nil {
			out[key] = value
		}
	}
	if s == nil {
		return out
	}
	var defaulted []Field
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			usable := field.Default != nil && !templated(field.Default)
			if v, ok := out[field.Key]; ok && (!usable || v != "") {
				continue
			}
			delete(out, field.Key)
			if usable {
				out[field.Key] = field.Default
				defaulted = append(defaulted, field)
			}
		}
	}
	for _, field := range defaulted {
		if field.VisibleWhen != nil && !field.VisibleWhen.Matches(out) {
			delete(out, field.Key)
		}
	}
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			if _, ok := out[field.Key]; !ok && field.Type == FieldToggle {
				out[field.Key] = false
			}
		}
	}
	return out
}

// templated reports whether a default holds a ${...} token at any depth.
func templated(v any) bool {
	switch t := v.(type) {
	case string:
		return strings.Contains(t, "${")
	case map[string]any:
		for _, item := range t {
			if templated(item) {
				return true
			}
		}
	case map[string]string:
		for _, item := range t {
			if strings.Contains(item, "${") {
				return true
			}
		}
	case []any:
		for _, item := range t {
			if templated(item) {
				return true
			}
		}
	case []string:
		for _, item := range t {
			if strings.Contains(item, "${") {
				return true
			}
		}
	}
	return false
}

// HasFileField reports whether the schema can submit browser File values and
// therefore requires multipart/form-data binding at the server boundary.
func (s Schema) HasFileField() bool {
	found := false
	for _, group := range s.Groups {
		walkFields(group.Fields, func(f Field) {
			if f.Type == FieldFile {
				found = true
			}
		})
	}
	return found
}

// walkFields visits every field, recursing into object Fields and array Items.
func walkFields(fields []Field, visit func(Field)) {
	for _, f := range fields {
		visit(f)
		walkFields(f.Fields, visit)
		if f.Item != nil {
			walkFields([]Field{*f.Item}, visit)
		}
	}
}
