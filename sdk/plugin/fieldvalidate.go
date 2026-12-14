package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// FieldError locates one invalid value. Path is the field key, extended with
// ".sub" for object fields, "[i]" for array items and "[\"key\"]" for map
// entries; Field is the top-level key the path starts from.
type FieldError struct {
	Field   string `json:"field"`
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError carries every field error found in one input. It unwraps to
// ErrInvalidInput so the boundary maps it to 400.
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		parts = append(parts, f.Path+": "+f.Message)
	}
	return ErrInvalidInput.Error() + ": " + strings.Join(parts, "; ")
}

func (e *ValidationError) Unwrap() error { return ErrInvalidInput }

// ValidateValues checks a decoded value map against the schema: per-field
// visibility, required-ness, type, options, validators, and composite
// (object/array/map) contents. File fields are satisfied by the caller-supplied
// uploaded set. It is the shared validator behind the route wrapper
// (ValidateSchema) and the control-plane connection-config check.
func (s Schema) ValidateValues(values map[string]any, uploaded map[string]bool) error {
	return s.ValidateValuesWithContext(values, uploaded, nil)
}

func (s Schema) ValidateValuesWithContext(values map[string]any, uploaded map[string]bool, context map[string]any) error {
	conditionValues := mergedConditionValues(values, context)
	v := &fieldValidator{}
	known := map[string]bool{}
	for _, group := range s.Groups {
		for _, field := range group.Fields {
			known[field.Key] = true
			value := values[field.Key]
			if !visible(field.VisibleWhen, conditionValues) {
				v.shape(field.Key, field, value, field.Key)
				continue
			}
			if field.Type == FieldFile {
				if field.Required && !uploaded[field.Key] && emptyValue(value) {
					v.add(field.Key, field.Key, requiredMessage(field))
				}
				continue
			}
			v.field(field.Key, field, value, field.Key)
		}
	}
	for _, key := range sortedKeys(values) {
		if !known[key] {
			return fmt.Errorf("%w: unknown field %q", ErrInvalidInput, key)
		}
	}
	for key := range uploaded {
		if !known[key] {
			return fmt.Errorf("%w: unknown upload field %q", ErrInvalidInput, key)
		}
	}
	return v.err()
}

type fieldValidator struct {
	errs []FieldError
}

func (v *fieldValidator) add(top, path, msg string) {
	v.errs = append(v.errs, FieldError{Field: top, Path: path, Message: msg})
}

func (v *fieldValidator) err() error {
	if len(v.errs) == 0 {
		return nil
	}
	return &ValidationError{Fields: v.errs}
}

func (v *fieldValidator) field(top string, field Field, value any, path string) {
	switch field.Type {
	case FieldObject:
		v.object(top, field, value, path, true)
	case FieldArray:
		v.array(top, field, value, path)
	case FieldMap:
		v.mapField(top, field, value, path)
	default:
		if emptyValue(value) {
			if msg := emptyCompositeError(field, value); msg != "" {
				v.add(top, path, msg)
			} else if field.Required {
				v.add(top, path, requiredMessage(field))
			}
			return
		}
		if msg := scalarError(field, value); msg != "" {
			v.add(top, path, msg)
		}
	}
}

// emptyCompositeError refuses [] and {} for a field that takes neither: they
// count as blank, but a handler binding the field would still receive them.
func emptyCompositeError(field Field, value any) string {
	switch value.(type) {
	case []any, map[string]any:
		return typeError(field, value)
	}
	return ""
}

// item is how array and map entries are checked: an entry exists, so an
// object entry is validated even when blank.
func (v *fieldValidator) item(top string, field Field, value any, path string) {
	if field.Type == FieldObject {
		v.object(top, field, value, path, false)
		return
	}
	v.field(top, field, value, path)
}

func (v *fieldValidator) object(top string, field Field, value any, path string, omitBlank bool) {
	if value == nil {
		value = map[string]any{}
	}
	obj, ok := value.(map[string]any)
	if !ok {
		v.add(top, path, "Must be an object.")
		return
	}
	known := make(map[string]bool, len(field.Fields))
	for _, sub := range field.Fields {
		known[sub.Key] = true
	}
	// Unknown keys are refused before the blank check: an object holding only
	// unknown keys is blank, yet a handler decoding it would still bind them.
	for _, key := range sortedKeys(obj) {
		if !known[key] {
			v.add(top, path+"."+key, "Unknown field.")
		}
	}
	for _, sub := range field.Fields {
		if !visible(sub.VisibleWhen, obj) {
			v.shape(top, sub, obj[sub.Key], path+"."+sub.Key)
		}
	}
	if omitBlank && blankObject(field, obj) {
		if field.Required {
			v.add(top, path, requiredMessage(field))
		}
		return
	}
	for _, sub := range field.Fields {
		if visible(sub.VisibleWhen, obj) {
			v.field(top, sub, obj[sub.Key], path+"."+sub.Key)
		}
	}
}

// shape checks the value of a hidden field for its type and unknown keys only.
// A hidden field is never required, but it must not carry what a shown one
// could not; the route gate strips it before the handler runs.
func (v *fieldValidator) shape(top string, field Field, value any, path string) {
	if value == nil {
		return
	}
	switch field.Type {
	case FieldFile, FieldJSON:
	case FieldObject:
		obj, ok := value.(map[string]any)
		if !ok {
			v.add(top, path, "Must be an object.")
			return
		}
		known := make(map[string]bool, len(field.Fields))
		for _, sub := range field.Fields {
			known[sub.Key] = true
			v.shape(top, sub, obj[sub.Key], path+"."+sub.Key)
		}
		for _, key := range sortedKeys(obj) {
			if !known[key] {
				v.add(top, path+"."+key, "Unknown field.")
			}
		}
	case FieldArray:
		list, ok := value.([]any)
		if !ok {
			v.add(top, path, "Must be a list.")
			return
		}
		if field.Item != nil {
			for i, item := range list {
				v.shape(top, *field.Item, item, path+"["+strconv.Itoa(i)+"]")
			}
		}
	case FieldMap:
		m, ok := value.(map[string]any)
		if !ok {
			v.add(top, path, "Must be a map.")
			return
		}
		if field.Item != nil {
			for _, key := range sortedKeys(m) {
				v.shape(top, *field.Item, m[key], path+"["+strconv.Quote(key)+"]")
			}
		}
	default:
		if emptyValue(value) {
			if msg := emptyCompositeError(field, value); msg != "" {
				v.add(top, path, msg)
			}
			return
		}
		if msg := typeError(field, value); msg != "" {
			v.add(top, path, msg)
		}
	}
}

func (v *fieldValidator) array(top string, field Field, value any, path string) {
	if value == nil {
		value = []any{}
	}
	list, ok := value.([]any)
	if !ok {
		v.add(top, path, "Must be a list.")
		return
	}
	if len(list) == 0 {
		if field.Required {
			v.add(top, path, requiredMessage(field))
		}
		return
	}
	if field.MinItems > 0 && len(list) < field.MinItems {
		v.add(top, path, fmt.Sprintf("Add at least %d.", field.MinItems))
	}
	if field.MaxItems > 0 && len(list) > field.MaxItems {
		v.add(top, path, fmt.Sprintf("At most %d allowed.", field.MaxItems))
	}
	if field.Item == nil {
		return
	}
	for i, item := range list {
		v.item(top, *field.Item, item, path+"["+strconv.Itoa(i)+"]")
	}
}

func (v *fieldValidator) mapField(top string, field Field, value any, path string) {
	if value == nil {
		value = map[string]any{}
	}
	m, ok := value.(map[string]any)
	if !ok {
		v.add(top, path, "Must be a map.")
		return
	}
	if len(m) == 0 {
		if field.Required {
			v.add(top, path, requiredMessage(field))
		}
		return
	}
	for _, key := range sortedKeys(m) {
		if strings.TrimSpace(key) == "" {
			v.add(top, path, "Keys cannot be blank.")
			continue
		}
		if field.Item != nil {
			v.item(top, *field.Item, m[key], path+"["+strconv.Quote(key)+"]")
		}
	}
}

// blankObject reports whether every visible sub-field of an object is empty, so
// an untouched optional object is omitted instead of failing its sub-fields.
func blankObject(field Field, obj map[string]any) bool {
	for _, sub := range field.Fields {
		if !visible(sub.VisibleWhen, obj) {
			continue
		}
		val := obj[sub.Key]
		if sub.Type == FieldObject {
			if m, ok := val.(map[string]any); ok && blankObject(sub, m) {
				continue
			}
		}
		if !emptyValue(val) {
			return false
		}
	}
	return true
}

func requiredMessage(field Field) string {
	label := field.Label
	if label == "" {
		label = field.Key
	}
	return label + " is required."
}

func scalarError(field Field, value any) string {
	if msg := typeError(field, value); msg != "" {
		return msg
	}
	if len(field.Options) > 0 && (field.Type == FieldSelect || field.Type == FieldMultiSelect || field.Type == FieldRadio) {
		if !optionsAllow(field, value) {
			return "Invalid choice."
		}
	}
	for _, rule := range field.Validators {
		if msg := validatorError(rule, value); msg != "" {
			if rule.Message != "" {
				return rule.Message
			}
			return msg
		}
	}
	return ""
}

func typeError(field Field, value any) string {
	switch field.Type {
	case FieldCredentialRef:
		if field.Credential != nil && field.Credential.Multiple {
			if _, ok := CredentialIDs(value); !ok {
				return "Must be a list of credentials."
			}
		} else if _, ok := value.(string); !ok {
			return "Must be text."
		}
	case FieldText, FieldEmail, FieldURL, FieldTel, FieldPassword, FieldTextarea, FieldDuration, FieldAutocomplete:
		if _, ok := value.(string); !ok {
			return "Must be text."
		}
	case FieldNumber, FieldStepper, FieldSlider:
		if _, ok := numberValue(value); !ok {
			return "Must be a number."
		}
	case FieldDecimal:
		if !isDecimal(value) {
			return "Must be a number."
		}
	case FieldToggle:
		if _, ok := value.(bool); !ok {
			return "Must be true or false."
		}
	case FieldSelect, FieldRadio:
		if !isScalar(value) {
			return "Must be a single value."
		}
	case FieldMultiSelect:
		items, ok := value.([]any)
		if !ok {
			return "Must be a list."
		}
		for _, item := range items {
			if !isScalar(item) {
				return "Each choice must be a single value."
			}
		}
	}
	return ""
}

// isScalar reports a text, number or boolean value: what a choice can be. An
// object such as {"$ne": ""} must never pass as a choice.
func isScalar(value any) bool {
	switch value.(type) {
	case string, bool, float64, float32, int, int64, int32, json.Number:
		return true
	}
	return false
}

// CheckChoice reports a ValidationError on field when value is not one of
// allowed (each item, for a list). The gateway checks a field with static
// Options itself; for one whose options come from an OptionsSource it only
// checks that the value is a single value (a list of them for a multi-select),
// so the handler checks membership against the live list with CheckChoice.
func CheckChoice(field string, value any, allowed []any) error {
	in := func(item any) bool {
		for _, a := range allowed {
			if looseEqual(a, item) {
				return true
			}
		}
		return false
	}
	ok := isScalar(value) && in(value)
	if items, isList := value.([]any); isList {
		ok = true
		for _, item := range items {
			ok = ok && isScalar(item) && in(item)
		}
	}
	if ok {
		return nil
	}
	return &ValidationError{Fields: []FieldError{{Field: field, Path: field, Message: "Invalid choice."}}}
}

func isDecimal(value any) bool {
	if s, ok := value.(string); ok {
		return IsDecimalText(s)
	}
	_, ok := numberValue(value)
	return ok
}

func optionsAllow(field Field, value any) bool {
	allowed := func(item any) bool {
		for _, option := range field.Options {
			if looseEqual(option.Value, item) {
				return true
			}
		}
		return false
	}
	if field.Type == FieldMultiSelect {
		items, _ := value.([]any)
		for _, item := range items {
			if !allowed(item) {
				return false
			}
		}
		return true
	}
	return allowed(value)
}

func validatorError(rule Validator, value any) string {
	switch rule.Type {
	case ValidatorMin, ValidatorMax:
		return boundError(rule, value)
	case ValidatorRegex:
		// A rule the server cannot evaluate fails closed; registration rejects
		// such patterns, so this only guards unregistered schemas.
		pattern, ok := rule.Value.(string)
		if !ok {
			return "Invalid format."
		}
		re, err := compiledPattern(pattern)
		if err != nil {
			return "Invalid format."
		}
		switch value.(type) {
		case string, bool, float64, float32, int, int64, int32, json.Number:
			if !re.MatchString(scalarString(value)) {
				return "Invalid format."
			}
		}
	case ValidatorOneOf:
		if !inList(value, rule.Value) {
			return "Invalid choice."
		}
	}
	return ""
}

// boundError checks numbers by value and strings by character (code point)
// count, matching what a user perceives as length.
func boundError(rule Validator, value any) string {
	limit, ok := numberValue(rule.Value)
	if !ok {
		return ""
	}
	isMin := rule.Type == ValidatorMin
	word := "most"
	if isMin {
		word = "least"
	}
	bound := scalarString(rule.Value)
	out := func(n float64) bool { return (isMin && n < limit) || (!isMin && n > limit) }
	if n, ok := numberValue(value); ok && out(n) {
		return fmt.Sprintf("Must be at %s %s.", word, bound)
	}
	if s, ok := value.(string); ok && out(float64(utf8.RuneCountInString(s))) {
		return fmt.Sprintf("Must be at %s %s characters.", word, bound)
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// FieldErrorsFrom extracts per-field errors from err, or nil when err carries
// none.
func FieldErrorsFrom(err error) []FieldError {
	var ve *ValidationError
	if !errors.As(err, &ve) {
		return nil
	}
	return ve.Fields
}

// CredentialIDs reads a credential_ref value: one id, or a list of ids for a
// Multiple field. Blank ids are dropped; ok is false for any other shape.
func CredentialIDs(value any) ([]string, bool) {
	var raw []any
	switch v := value.(type) {
	case nil:
		return nil, true
	case string:
		raw = []any{v}
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	case []any:
		raw = v
	default:
		return nil, false
	}
	var ids []string
	for _, r := range raw {
		s, ok := r.(string)
		if !ok {
			return nil, false
		}
		if s = strings.TrimSpace(s); s != "" && !slices.Contains(ids, s) {
			ids = append(ids, s)
		}
	}
	return ids, true
}
