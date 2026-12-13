package plugin

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// StripHidden deletes, in place, the values of every field the schema hides for
// these values, at any depth (object sub-fields, array items and map entries of
// object type). Visibility is judged as validation judges it, before anything
// is removed. It reports whether anything was removed.
func (s Schema) StripHidden(values map[string]any) bool {
	var fields []Field
	for _, group := range s.Groups {
		fields = append(fields, group.Fields...)
	}
	return stripFields(fields, values)
}

func stripFields(fields []Field, obj map[string]any) bool {
	var hidden []string
	for _, f := range fields {
		if _, ok := obj[f.Key]; ok && !visible(f.VisibleWhen, obj) {
			hidden = append(hidden, f.Key)
		}
	}
	for _, key := range hidden {
		delete(obj, key)
	}
	changed := len(hidden) > 0
	for _, f := range fields {
		if val, ok := obj[f.Key]; ok && stripValue(f, val) {
			changed = true
		}
	}
	return changed
}

func stripValue(f Field, val any) bool {
	changed := false
	switch f.Type {
	case FieldObject:
		if m, ok := val.(map[string]any); ok {
			changed = stripFields(f.Fields, m)
		}
	case FieldArray:
		if list, ok := val.([]any); ok && f.Item != nil {
			for _, item := range list {
				changed = stripValue(*f.Item, item) || changed
			}
		}
	case FieldMap:
		if m, ok := val.(map[string]any); ok && f.Item != nil {
			for _, item := range m {
				changed = stripValue(*f.Item, item) || changed
			}
		}
	}
	return changed
}

// stripHiddenInput removes hidden fields' values from what the handler reads
// (Bind, Body, uploads), so a caller cannot pass a value through a field its
// own input hid. Numbers keep their exact text.
func (rc *RequestContext) stripHiddenInput(schema *Schema) error {
	if rc.form != nil {
		values := formValues(rc.form)
		schema.StripHidden(values)
		for key := range rc.form {
			if _, ok := values[key]; !ok {
				delete(rc.form, key)
			}
		}
		rc.formInput = values
		rc.dropHiddenUploads(schema, values)
		return nil
	}
	values := map[string]any{}
	if len(rc.body) > 0 {
		dec := json.NewDecoder(bytes.NewReader(rc.body))
		dec.UseNumber()
		if err := dec.Decode(&values); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalidInput, err)
		}
		if values == nil {
			values = map[string]any{}
		}
	}
	stripped := schema.StripHidden(values)
	rc.dropHiddenUploads(schema, values)
	if !stripped {
		return nil
	}
	body, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidInput, err)
	}
	rc.body = body
	return nil
}

// dropHiddenUploads discards files sent for a file field the input hides.
func (rc *RequestContext) dropHiddenUploads(schema *Schema, values map[string]any) {
	for _, group := range schema.Groups {
		for _, f := range group.Fields {
			if f.Type == FieldFile && !visible(f.VisibleWhen, values) {
				delete(rc.files, f.Key)
			}
		}
	}
}
