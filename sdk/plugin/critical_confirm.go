package plugin

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// ConfirmHeader carries what a person typed to confirm a critical request,
// percent-encoded. The gateway refuses a critical request unless it equals the
// phrase the gateway derives from the request itself, so the confirmation is
// bound to what runs, whoever sends it.
const ConfirmHeader = "X-ShellCN-Confirm"

// ConfirmHeaderMaxBytes caps the encoded confirmation.
const ConfirmHeaderMaxBytes = 512

// ConfirmTargetsShown caps the targets a confirmation summary lists.
const ConfirmTargetsShown = 20

// ConfirmTarget says which request value a person types to confirm a critical
// route. Set exactly one of Param (a route parameter, from the path or the
// panel's params), Field (a top-level input field) or Connection (the
// connection's name, for an operation on the whole connection). The zero
// value is the route's last path parameter; a critical route without one must
// declare its target, or it fails validation.
type ConfirmTarget struct {
	Param      string `json:"param,omitempty"`
	Field      string `json:"field,omitempty"`
	Connection bool   `json:"connection,omitempty"`
}

// ConfirmParam confirms with a route parameter's value.
func ConfirmParam(name string) ConfirmTarget { return ConfirmTarget{Param: name} }

// ConfirmField confirms with an input field's value.
func ConfirmField(key string) ConfirmTarget { return ConfirmTarget{Field: key} }

// ConfirmConnection confirms with the connection's name.
var ConfirmConnection = ConfirmTarget{Connection: true}

func (t ConfirmTarget) set() int {
	n := 0
	if t.Param != "" {
		n++
	}
	if t.Field != "" {
		n++
	}
	if t.Connection {
		n++
	}
	return n
}

// Confirmation is what a critical request must carry to run.
//
// Expected is the phrase to type, derived from the request:
//   - a route parameter or a scalar field: its value as text;
//   - a list field with one item that is a string or a number: that item;
//   - a list field with any other content (several items, or one object):
//     the number of items, which Count also holds;
//   - the connection: its name.
//
// A target that is missing, empty, an empty list, a boolean or an object makes
// the request unconfirmable (ErrInvalidInput), so it never runs.
type Confirmation struct {
	Required bool
	Expected string
	Count    int
	// Targets names what will be acted on, at most ConfirmTargetsShown.
	Targets []string
	// Context is what the route declares about the target, so a person sees
	// the whole of what is affected (the schema of a table), not only the
	// phrase: its path parameters in path order, a parameter target, then
	// the input's text, number and select fields that are not secret. A
	// parameter the caller sent that the route does not declare is never
	// shown back.
	Context []ConfirmContext
	// Reversible is the route's Reversible: the prompt does not say the
	// action cannot be undone.
	Reversible bool
}

// ConfirmContext is one value a confirmation shows. Target marks the entry
// the phrase comes from, so a client names that entry and no other.
type ConfirmContext struct {
	Name   string
	Value  string
	Target ContextTarget
}

// ContextTarget says whether a context entry is the confirmation target, and
// whether it is a route parameter or an input field.
type ContextTarget string

const (
	ContextTargetParam ContextTarget = "param"
	ContextTargetField ContextTarget = "field"
)

// ConfirmRequest is a critical request's values the confirmation is derived
// from: its route parameters, its input and its connection's name.
type ConfirmRequest struct {
	Params     map[string]string
	Input      map[string]any
	Connection string
}

// ConfirmationFor is the confirmation a request needs, judged on the values
// the handler will read.
func (r Route) ConfirmationFor(req ConfirmRequest) (Confirmation, error) {
	input := r.Input.RequestValues(req.Input)
	if !r.IsCritical(input) {
		return Confirmation{}, nil
	}
	need, err := r.targetConfirmation(req, input)
	if err != nil {
		return Confirmation{}, err
	}
	need.Context = r.confirmContext(req.Params, input)
	need.Reversible = r.Reversible
	return need, nil
}

func (r Route) targetConfirmation(req ConfirmRequest, input map[string]any) (Confirmation, error) {
	t := r.confirmTarget()
	switch {
	case t.Connection:
		return named(req.Connection, "the connection")
	case t.Param != "":
		return named(req.Params[t.Param], fmt.Sprintf("parameter %q", t.Param))
	case t.Field != "":
		if err := r.checkTargetKeys(req.Input, t.Field); err != nil {
			return Confirmation{}, err
		}
		return fieldConfirmation(input[t.Field], t.Field)
	}
	return Confirmation{}, fmt.Errorf("%w: route %s declares no confirmation target", ErrInvalidInput, r.ID)
}

// checkTargetKeys refuses a body whose keys could make the handler read a
// different target than the confirmed one: a key equal to the target but for
// case (a struct bind matches keys case-insensitively, the last one winning),
// and, on a route with no input schema to reject unknown keys, any other key.
func (r Route) checkTargetKeys(body map[string]any, field string) error {
	for key := range body {
		if key == field {
			continue
		}
		if strings.EqualFold(key, field) {
			return fmt.Errorf("%w: field %q differs from %q only by case", ErrInvalidInput, key, field)
		}
		if r.Input == nil {
			return fmt.Errorf("%w: unknown field %q", ErrInvalidInput, key)
		}
	}
	return nil
}

func (r Route) confirmContext(params map[string]string, input map[string]any) []ConfirmContext {
	var out []ConfirmContext
	t := r.confirmTarget()
	add := func(name, value string, kind ContextTarget) {
		if CanonicalPhrase(value) != "" && !slices.ContainsFunc(out, func(c ConfirmContext) bool { return c.Name == name }) {
			out = append(out, ConfirmContext{Name: name, Value: value, Target: kind})
		}
	}
	paramTarget := func(name string) ContextTarget {
		if name == t.Param {
			return ContextTargetParam
		}
		return ""
	}
	for _, name := range PathParams(r.Path) {
		add(name, params[name], paramTarget(name))
	}
	if t.Param != "" {
		add(t.Param, params[t.Param], ContextTargetParam)
	}
	if r.Input == nil {
		return out
	}
	for _, g := range r.Input.Groups {
		for _, f := range g.Fields {
			if !contextField(f) {
				continue
			}
			if text, ok := scalarText(input[f.Key]); ok {
				kind := ContextTarget("")
				if f.Key == t.Field {
					kind = ContextTargetField
				}
				add(f.Key, text, kind)
			}
		}
	}
	return out
}

func contextField(f Field) bool {
	if f.Secret {
		return false
	}
	switch f.Type {
	case FieldText, FieldNumber, FieldSelect, FieldRadio, FieldAutocomplete:
		return true
	}
	return false
}

// RequestConfirmation is ConfirmationFor over the request's own values.
func (r Route) RequestConfirmation(rc *RequestContext, connection string) (Confirmation, error) {
	if !r.Critical && r.CriticalWhen == nil {
		return Confirmation{}, nil
	}
	values, err := rc.inputValues()
	if err != nil {
		return Confirmation{}, err
	}
	return r.ConfirmationFor(ConfirmRequest{Params: rc.params, Input: values, Connection: connection})
}

// confirmTarget is the declared target, else the last path parameter.
func (r Route) confirmTarget() ConfirmTarget {
	if r.ConfirmTarget.set() > 0 {
		return r.ConfirmTarget
	}
	if names := PathParams(r.Path); len(names) > 0 {
		return ConfirmParam(names[len(names)-1])
	}
	return ConfirmTarget{}
}

func named(value, what string) (Confirmation, error) {
	if CanonicalPhrase(value) == "" {
		return Confirmation{}, fmt.Errorf("%w: the request names no target in %s, so it cannot be confirmed", ErrInvalidInput, what)
	}
	return Confirmation{Required: true, Expected: value, Targets: []string{value}}, nil
}

func fieldConfirmation(v any, key string) (Confirmation, error) {
	what := fmt.Sprintf("field %q", key)
	if text, ok := scalarText(v); ok {
		return named(text, what)
	}
	var items []any
	switch list := v.(type) {
	case []any:
		items = list
	case []string:
		for _, s := range list {
			items = append(items, s)
		}
	default:
		return Confirmation{}, fmt.Errorf("%w: %s is not a target the request can be confirmed by", ErrInvalidInput, what)
	}
	if len(items) == 0 {
		return Confirmation{}, fmt.Errorf("%w: the request names no target in %s, so it cannot be confirmed", ErrInvalidInput, what)
	}
	var names []string
	for _, item := range items {
		text, ok := scalarText(item)
		if !ok {
			continue
		}
		if CanonicalPhrase(text) == "" {
			return Confirmation{}, fmt.Errorf("%w: %s names an empty target, so it cannot be confirmed", ErrInvalidInput, what)
		}
		if len(names) < ConfirmTargetsShown {
			names = append(names, text)
		}
	}
	if len(items) == 1 && len(names) == 1 {
		return Confirmation{Required: true, Expected: names[0], Targets: names}, nil
	}
	n := len(items)
	return Confirmation{Required: true, Expected: strconv.Itoa(n), Count: n, Targets: names}, nil
}

func scalarText(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64), true
	case int:
		return strconv.Itoa(t), true
	case int64:
		return strconv.FormatInt(t, 10), true
	}
	return "", false
}

// CanonicalPhrase is how a typed confirmation and the expected phrase are
// compared: invalid UTF-8, control and format characters (zero-width spaces,
// direction marks) removed, NFC-normalized, surrounding space trimmed. Case is
// kept.
func CanonicalPhrase(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	return strings.TrimSpace(norm.NFC.String(s))
}

// Matches reports whether typed confirms c.
func (c Confirmation) Matches(typed string) bool {
	want := CanonicalPhrase(c.Expected)
	return want != "" && CanonicalPhrase(typed) == want
}

// PathParams lists the {name} segments of a route path, in order.
func PathParams(path string) []string {
	var out []string
	for {
		start := strings.IndexByte(path, '{')
		if start < 0 {
			return out
		}
		path = path[start+1:]
		end := strings.IndexByte(path, '}')
		if end < 0 {
			return out
		}
		if name := strings.TrimSpace(path[:end]); name != "" {
			out = append(out, name)
		}
		path = path[end+1:]
	}
}

// validateConfirmTarget fails a critical route whose confirmation target is
// not declared or cannot be a typed phrase, so the gateway never has to guess.
func validateConfirmTarget(rt Route, add func(string, ...any)) {
	if !rt.Critical && rt.CriticalWhen == nil {
		if rt.ConfirmTarget.set() > 0 {
			add("route %q declares a confirmTarget but is not critical", rt.ID)
		}
		return
	}
	t := rt.ConfirmTarget
	if t.set() > 1 {
		add("route %q confirmTarget must set exactly one of param, field or connection", rt.ID)
		return
	}
	if t.set() == 0 {
		if len(PathParams(rt.Path)) == 0 {
			add("route %q is critical but has no path parameter to confirm with; declare ConfirmTarget (a param, an input field or the connection)", rt.ID)
		}
		return
	}
	if t.Field == "" {
		return
	}
	if rt.Input == nil {
		// PreviewIDs reads exactly {"ids": [...]} and refuses any other key.
		if t.Field != PreviewIDsKey {
			add("route %q confirmTarget field %q needs an input schema that declares it", rt.ID, t.Field)
		}
		return
	}
	f, ok := rt.Input.topField(t.Field)
	if !ok {
		add("route %q confirmTarget field %q is not a top-level input field", rt.ID, t.Field)
		return
	}
	if !confirmableField(f) {
		add("route %q confirmTarget field %q must be text, a number, a select or a list of them, not %s", rt.ID, t.Field, f.Type)
	}
}

func confirmableField(f Field) bool {
	if f.Secret {
		return false
	}
	switch f.Type {
	case FieldPassword, FieldToggle, FieldObject, FieldCredentialRef, FieldFile:
		return false
	case FieldArray:
		return f.Item == nil || confirmableField(*f.Item) && f.Item.Type != FieldArray
	}
	return true
}

// topField finds a top-level input field by key.
func (s *Schema) topField(key string) (Field, bool) {
	for _, g := range s.Groups {
		for _, f := range g.Fields {
			if f.Key == key {
				return f, true
			}
		}
	}
	return Field{}, false
}
