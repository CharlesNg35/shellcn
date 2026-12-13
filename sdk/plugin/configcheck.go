package plugin

import "context"

// ConfigChecker is an optional plugin capability for config checks the schema
// cannot express. The core runs it when a connection is saved, after schema
// validation, and reports the field errors on the form like schema errors. A
// returned error fails the save as a whole (the check could not run).
type ConfigChecker interface {
	CheckConfig(ctx context.Context, config map[string]any) ([]FieldError, error)
}
