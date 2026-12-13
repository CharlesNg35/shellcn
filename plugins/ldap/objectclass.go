package ldap

import (
	"sort"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/plugins/shared/natsort"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func objectClassAddSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Object class", Fields: []plugin.Field{
		{Key: "object_class", Label: "Object class", Type: plugin.FieldAutocomplete, Required: true, OptionsSource: &plugin.DataSource{RouteID: "ldap.schema.classes"}, Help: "Usually an auxiliary class such as posixAccount or shadowAccount."},
		{Key: "attributes", Label: "Required attributes", Type: plugin.FieldMap, KeyLabel: "Attribute", KeyPlaceholder: "uidNumber", AddLabel: "Add attribute", Help: "Values for attributes the class requires that the entry doesn't have yet. They are added in the same change.", Item: &plugin.Field{Type: plugin.FieldArray, ItemLabel: "Value", MinItems: 1, Item: &plugin.Field{Type: plugin.FieldText}}},
	}}}}
}

// schemaClasses offers the server's object classes for the add form.
func schemaClasses(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	schema := s.schema()
	names := schema.classNames()
	if len(names) == 0 {
		for _, o := range commonObjectClassOptions() {
			names = append(names, o.Value.(string))
		}
	}
	sort.Slice(names, func(i, j int) bool { return natsort.Less(strings.ToLower(names[i]), strings.ToLower(names[j])) })
	rows := make([]plugin.TableRow, 0, len(names))
	for _, n := range names {
		label := n
		if c := schema.classes[strings.ToLower(n)]; c != nil && c.Kind != "" {
			label = n + " (" + c.Kind + ")"
		}
		rows = append(rows, plugin.TableRow{"value": n, "label": label})
	}
	return paginate(rc, filterOptions(rows, rc))
}

func filterOptions(rows []plugin.TableRow, rc *plugin.RequestContext) []plugin.TableRow {
	req, err := rc.Page()
	if err != nil {
		return rows
	}
	q := strings.ToLower(req.Search())
	if q == "" {
		return rows
	}
	out := rows[:0:0]
	for _, r := range rows {
		if strings.Contains(strings.ToLower(r["value"].(string)), q) {
			out = append(out, r)
		}
	}
	return out
}

func addObjectClass(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		ObjectClass string         `json:"object_class" validate:"required"`
		Attributes  map[string]any `json:"attributes"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	class := strings.TrimSpace(req.ObjectClass)
	entry, err := lookupEntry(s, dn)
	if err != nil {
		return nil, err
	}
	for _, c := range entry.GetAttributeValues("objectClass") {
		if strings.EqualFold(c, class) {
			return nil, fieldError("object_class", "The entry already has "+c+".")
		}
	}
	given := map[string]bool{}
	for name := range req.Attributes {
		given[strings.ToLower(name)] = true
	}
	if missing := missingRequired(s.schema(), entry, class, given); len(missing) > 0 {
		return nil, fieldError("attributes", class+" requires "+strings.Join(missing, ", ")+". Add a value for each.")
	}
	m := ldapv3.NewModifyRequest(dn, nil)
	m.Add("objectClass", []string{class})
	for name, values := range req.Attributes {
		if vals := attributeValues(values); len(vals) > 0 {
			m.Add(strings.TrimSpace(name), vals)
		}
	}
	return actionResult{OK: true}, ldapErr(s.conn.Modify(m))
}

// missingRequired lists the MUST attributes of class that neither the entry
// nor the form supplies.
func missingRequired(schema *dirSchema, entry *ldapv3.Entry, class string, given map[string]bool) []string {
	have := map[string]bool{}
	for _, a := range entry.Attributes {
		have[strings.ToLower(baseAttrName(a.Name))] = true
	}
	var out []string
	c := schema.classes[strings.ToLower(class)]
	if c == nil {
		return nil
	}
	seen := map[string]bool{}
	visited := map[*objectClass]bool{}
	var walk func(*objectClass)
	walk = func(c *objectClass) {
		if visited[c] {
			return
		}
		visited[c] = true
		for _, m := range c.Must {
			key := strings.ToLower(m)
			if seen[key] || have[key] || given[key] || key == "objectclass" {
				continue
			}
			seen[key] = true
			out = append(out, m)
		}
		for _, sup := range c.Sup {
			if p := schema.classes[strings.ToLower(sup)]; p != nil {
				walk(p)
			}
		}
	}
	walk(c)
	sort.Strings(out)
	return out
}
