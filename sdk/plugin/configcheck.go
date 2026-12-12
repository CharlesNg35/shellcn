package plugin

// ConfigChecker is an optional plugin capability for config checks the schema
// cannot express. The core runs it when a connection is saved, after schema
// validation, and reports the errors on the form like schema errors.
type ConfigChecker interface {
	CheckConfig(config map[string]any) []FieldError
}
