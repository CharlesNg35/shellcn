package ldap

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// Each attribute value is its own grid row, so editing one value of a
// multi-valued attribute changes only that value. The row key carries the
// exact original bytes (base64), which keeps binary and odd values intact.
func entryAttributes(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	entry, err := lookupEntry(s, dn)
	if err != nil {
		return nil, err
	}
	return plugin.PageRows(rc, attributeRows(s.schema(), entry))
}

func attributeRows(schema *dirSchema, entry *ldapv3.Entry) []plugin.TableRow {
	required := schema.required(entry.GetAttributeValues("objectClass"))
	rows := make([]plugin.TableRow, 0, len(entry.Attributes))
	for _, attr := range entry.Attributes {
		if schema.operational(attr.Name) {
			continue
		}
		binary := schema.isBinary(attr.Name) || !allText(attr.ByteValues)
		syntax := schema.syntaxLabel(attr.Name)
		if binary && syntax == "" {
			syntax = "Binary"
		}
		for _, raw := range attr.ByteValues {
			value := string(raw)
			if binary {
				value = fmt.Sprintf("binary · %s", byteCount(len(raw)))
			}
			rows = append(rows, plugin.TableRow{
				"attribute": attr.Name,
				"value":     value,
				"raw":       base64.StdEncoding.EncodeToString(raw),
				"syntax":    syntax,
				"required":  required[strings.ToLower(baseAttrName(attr.Name))],
				"single":    schema.singleValued(attr.Name),
				"binary":    binary,
			})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i]["attribute"].(string), rows[j]["attribute"].(string)
		if oa, ob := strings.EqualFold(a, "objectClass"), strings.EqualFold(b, "objectClass"); oa != ob {
			return oa
		}
		return strings.ToLower(a) < strings.ToLower(b)
	})
	return rows
}

func allText(values [][]byte) bool {
	for _, v := range values {
		if !utf8.Valid(v) || strings.ContainsRune(string(v), 0) {
			return false
		}
	}
	return true
}

func byteCount(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d bytes", n)
	}
}

func addAttribute(rc *plugin.RequestContext) (any, error) {
	s, dn, m, err := mutationContext(rc)
	if err != nil {
		return nil, err
	}
	attr := strings.TrimSpace(fmt.Sprint(m.Values["attribute"]))
	if attr == "" || attr == "<nil>" {
		return nil, fieldError("attribute", "Enter the attribute name.")
	}
	values := attributeValues(m.Values["value"])
	if len(values) == 0 {
		return nil, fieldError("value", "Enter a value.")
	}
	if s.schema().isBinary(attr) {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "%s holds binary data, which can't be typed in the grid. Import it with an LDIF file (base64 value).", attr)
	}
	req := ldapv3.NewModifyRequest(dn, nil)
	req.Add(attr, values)
	return actionResult{OK: true}, ldapErr(s.conn.Modify(req))
}

func updateAttribute(rc *plugin.RequestContext) (any, error) {
	s, dn, m, err := mutationContext(rc)
	if err != nil {
		return nil, err
	}
	attr, old, err := valueKey(m.Key)
	if err != nil {
		return nil, err
	}
	if s.schema().isBinary(attr) || !utf8.Valid(old) {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "%s holds binary data, which can't be edited as text. Replace it with an LDIF import.", attr)
	}
	values := attributeValues(m.Values["value"])
	if len(values) != 1 {
		return nil, fieldError("value", "Enter one value. Add another row for each extra value.")
	}
	req := ldapv3.NewModifyRequest(dn, nil)
	if s.schema().singleValued(attr) {
		req.Replace(attr, values)
	} else {
		req.Delete(attr, []string{string(old)})
		req.Add(attr, values)
	}
	return actionResult{OK: true}, ldapErr(s.conn.Modify(req))
}

func deleteAttribute(rc *plugin.RequestContext) (any, error) {
	s, dn, m, err := mutationContext(rc)
	if err != nil {
		return nil, err
	}
	attr, old, err := valueKey(m.Key)
	if err != nil {
		return nil, err
	}
	req := ldapv3.NewModifyRequest(dn, nil)
	req.Delete(attr, []string{string(old)})
	return actionResult{OK: true}, ldapErr(s.conn.Modify(req))
}

// valueKey reads the row key: the attribute and the exact value it held.
func valueKey(key map[string]any) (string, []byte, error) {
	attr, _ := key["attribute"].(string)
	attr = strings.TrimSpace(attr)
	if attr == "" {
		return "", nil, fmt.Errorf("%w: attribute key is required", plugin.ErrInvalidInput)
	}
	raw, _ := key["raw"].(string)
	old, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || raw == "" {
		return "", nil, fmt.Errorf("%w: the row's original value is missing; refresh and retry", plugin.ErrInvalidInput)
	}
	return attr, old, nil
}
