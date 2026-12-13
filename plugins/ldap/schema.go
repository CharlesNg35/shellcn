package ldap

import (
	"strings"
	"sync"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

// attrType is what the editor needs from an attributeTypes definition.
type attrType struct {
	Names       []string
	Syntax      string
	SingleValue bool
	Sup         string
	NoUserMod   bool
}

type objectClass struct {
	Names []string
	Sup   []string
	Kind  string
	Must  []string
	May   []string
}

// dirSchema is the server's subschema, keyed by lower-cased name.
type dirSchema struct {
	attrs   map[string]*attrType
	classes map[string]*objectClass
}

// binarySyntaxes are the RFC 4517 / AD syntaxes whose values are octets, not
// text: editing them as text corrupts them.
var binarySyntaxes = map[string]bool{
	"1.3.6.1.4.1.1466.115.121.1.5":  true, // Binary
	"1.3.6.1.4.1.1466.115.121.1.8":  true, // Certificate
	"1.3.6.1.4.1.1466.115.121.1.9":  true, // Certificate List
	"1.3.6.1.4.1.1466.115.121.1.10": true, // Certificate Pair
	"1.3.6.1.4.1.1466.115.121.1.23": true, // Fax
	"1.3.6.1.4.1.1466.115.121.1.28": true, // JPEG
	"1.3.6.1.4.1.1466.115.121.1.40": true, // Octet String
	"1.3.6.1.4.1.1466.115.121.1.49": true, // Supported Algorithm
	"2.5.5.10":                      true, // AD String(Octet)
	"2.5.5.17":                      true, // AD SID
}

// binaryAttributes are binary whatever the schema says (some servers
// declare them with a text syntax or omit them from the subschema).
var binaryAttributes = map[string]bool{
	"jpegphoto": true, "photo": true, "usercertificate": true, "cacertificate": true,
	"certificaterevocationlist": true, "authorityrevocationlist": true, "crosscertificatepair": true,
	"usersmimecertificate": true, "userpkcs12": true, "objectguid": true, "objectsid": true,
	"thumbnailphoto": true, "audio": true, "msexchmailboxguid": true, "msexchmailboxsecuritydescriptor": true,
	"ntsecuritydescriptor": true, "tokengroups": true, "sidhistory": true, "msds-generationid": true,
}

var syntaxNames = map[string]string{
	"1.3.6.1.4.1.1466.115.121.1.7":  "Boolean",
	"1.3.6.1.4.1.1466.115.121.1.12": "DN",
	"1.3.6.1.4.1.1466.115.121.1.15": "Directory String",
	"1.3.6.1.4.1.1466.115.121.1.24": "Generalized Time",
	"1.3.6.1.4.1.1466.115.121.1.26": "IA5 String",
	"1.3.6.1.4.1.1466.115.121.1.27": "Integer",
	"1.3.6.1.4.1.1466.115.121.1.28": "JPEG",
	"1.3.6.1.4.1.1466.115.121.1.38": "OID",
	"1.3.6.1.4.1.1466.115.121.1.40": "Octet String",
	"1.3.6.1.4.1.1466.115.121.1.44": "Printable String",
	"1.3.6.1.4.1.1466.115.121.1.50": "Telephone Number",
	"1.3.6.1.4.1.1466.115.121.1.8":  "Certificate",
	"1.3.6.1.4.1.1466.115.121.1.5":  "Binary",
	"1.3.6.1.4.1.1466.115.121.1.36": "Numeric String",
	"1.3.6.1.4.1.1466.115.121.1.34": "Name and Optional UID",
}

func (d *dirSchema) attr(name string) *attrType {
	if d == nil {
		return nil
	}
	return d.attrs[strings.ToLower(baseAttrName(name))]
}

// syntax follows SUP chains, since a subtype often inherits its syntax.
func (d *dirSchema) syntax(name string) string {
	seen := map[string]bool{}
	for a := d.attr(name); a != nil; a = d.attr(a.Sup) {
		if a.Syntax != "" {
			return a.Syntax
		}
		key := strings.ToLower(a.Names[0])
		if seen[key] || a.Sup == "" {
			break
		}
		seen[key] = true
	}
	return ""
}

func (d *dirSchema) isBinary(name string) bool {
	base := strings.ToLower(baseAttrName(name))
	if binaryAttributes[base] || strings.HasSuffix(strings.ToLower(name), ";binary") {
		return true
	}
	return binarySyntaxes[d.syntax(name)]
}

// operational is true for server-maintained attributes nobody can edit,
// such as hasSubordinates, which the browser reads for the tree.
func (d *dirSchema) operational(name string) bool {
	if strings.EqualFold(name, "hasSubordinates") {
		return true
	}
	a := d.attr(name)
	return a != nil && a.NoUserMod
}

func (d *dirSchema) singleValued(name string) bool {
	a := d.attr(name)
	return a != nil && a.SingleValue
}

func (d *dirSchema) syntaxLabel(name string) string {
	oid := d.syntax(name)
	if oid == "" {
		return ""
	}
	if n, ok := syntaxNames[oid]; ok {
		return n
	}
	return oid
}

// required returns the MUST attributes of classes and their superclasses,
// lower-cased.
func (d *dirSchema) required(classes []string) map[string]bool {
	out := map[string]bool{}
	if d == nil {
		return out
	}
	seen := map[string]bool{}
	var walk func(string)
	walk = func(name string) {
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true
		c := d.classes[key]
		if c == nil {
			return
		}
		for _, m := range c.Must {
			out[strings.ToLower(m)] = true
			if a := d.attr(m); a != nil {
				for _, n := range a.Names {
					out[strings.ToLower(n)] = true
				}
			}
		}
		for _, s := range c.Sup {
			walk(s)
		}
	}
	for _, c := range classes {
		walk(c)
	}
	return out
}

func (d *dirSchema) classNames() []string {
	if d == nil {
		return nil
	}
	out := make([]string, 0, len(d.classes))
	seen := map[*objectClass]bool{}
	for _, c := range d.classes {
		if !seen[c] {
			seen[c] = true
			out = append(out, c.Names[0])
		}
	}
	return out
}

// baseAttrName drops attribute options: "userCertificate;binary" → "userCertificate".
func baseAttrName(name string) string {
	n, _, _ := strings.Cut(strings.TrimSpace(name), ";")
	return n
}

// parseSchema reads RFC 4512 attributeTypes and objectClasses values.
func parseSchema(attrDefs, classDefs []string) *dirSchema {
	d := &dirSchema{attrs: map[string]*attrType{}, classes: map[string]*objectClass{}}
	for _, def := range attrDefs {
		f := schemaFields(def)
		a := &attrType{
			Names:       f.list("NAME"),
			Syntax:      syntaxOID(f.one("SYNTAX")),
			SingleValue: f.flag("SINGLE-VALUE"),
			Sup:         f.one("SUP"),
			NoUserMod:   f.flag("NO-USER-MODIFICATION"),
		}
		if len(a.Names) == 0 {
			continue
		}
		for _, n := range a.Names {
			d.attrs[strings.ToLower(n)] = a
		}
	}
	for _, def := range classDefs {
		f := schemaFields(def)
		c := &objectClass{Names: f.list("NAME"), Sup: f.list("SUP"), Must: f.list("MUST"), May: f.list("MAY")}
		switch {
		case f.flag("STRUCTURAL"):
			c.Kind = "structural"
		case f.flag("AUXILIARY"):
			c.Kind = "auxiliary"
		case f.flag("ABSTRACT"):
			c.Kind = "abstract"
		}
		if len(c.Names) == 0 {
			continue
		}
		for _, n := range c.Names {
			d.classes[strings.ToLower(n)] = c
		}
	}
	return d
}

// syntaxOID drops a length bound: "1.3.6.1.4.1.1466.115.121.1.15{256}".
func syntaxOID(s string) string {
	oid, _, _ := strings.Cut(s, "{")
	return strings.Trim(oid, "'")
}

type schemaDef map[string][]string

func (f schemaDef) one(k string) string {
	if v := f[k]; len(v) > 0 {
		return v[0]
	}
	return ""
}
func (f schemaDef) list(k string) []string { return f[k] }
func (f schemaDef) flag(k string) bool     { _, ok := f[k]; return ok }

// schemaFields tokenizes "( oid NAME ( 'a' 'b' ) SYNTAX x SINGLE-VALUE )".
func schemaFields(def string) schemaDef {
	toks := schemaTokens(def)
	out := schemaDef{}
	if len(toks) > 0 && toks[0] == "(" {
		toks = toks[1:]
	}
	if len(toks) > 0 {
		toks = toks[1:] // numeric OID
	}
	for i := 0; i < len(toks); i++ {
		key := toks[i]
		if key == ")" || key == "(" || key == "$" {
			continue
		}
		var vals []string
		if i+1 < len(toks) && toks[i+1] == "(" {
			i += 2
			for ; i < len(toks) && toks[i] != ")"; i++ {
				if toks[i] != "$" {
					vals = append(vals, strings.Trim(toks[i], "'"))
				}
			}
		} else if i+1 < len(toks) && isSchemaValue(toks[i+1]) {
			i++
			vals = append(vals, strings.Trim(toks[i], "'"))
		}
		out[key] = vals
	}
	return out
}

// isSchemaValue tells a value token from the next keyword: keywords are
// upper-case words such as SINGLE-VALUE or X-ORIGIN.
func isSchemaValue(tok string) bool {
	if strings.HasPrefix(tok, "'") {
		return true
	}
	if tok == ")" || tok == "(" {
		return false
	}
	return strings.ToUpper(tok) != tok || strings.ContainsAny(tok, "0123456789.{")
}

func schemaTokens(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		c := s[i]
		switch c {
		case ' ', '\t', '\n', '\r':
			i++
		case '(', ')', '$':
			out = append(out, string(c))
			i++
		case '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				out = append(out, s[i:])
				return out
			}
			out = append(out, s[i:i+j+2])
			i += j + 2
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t\n\r()$'", rune(s[j])) {
				j++
			}
			out = append(out, s[i:j])
			i = j
		}
	}
	return out
}

// schemaCache loads the subschema once per session.
type schemaCache struct {
	once   sync.Once
	schema *dirSchema
}

func (s *Session) schema() *dirSchema {
	s.schemaCache.once.Do(func() {
		s.schemaCache.schema = loadSchema(s)
	})
	return s.schemaCache.schema
}

func loadSchema(s *Session) *dirSchema {
	timeout := int(s.opts.Timeout.Seconds())
	dse, err := s.conn.Search(ldapv3.NewSearchRequest("", ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, timeout, false, "(objectClass=*)", []string{"subschemaSubentry"}, nil))
	sub := "cn=Subschema"
	if err == nil && len(dse.Entries) > 0 {
		if v := dse.Entries[0].GetAttributeValue("subschemaSubentry"); v != "" {
			sub = v
		}
	}
	res, err := s.conn.Search(ldapv3.NewSearchRequest(sub, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, timeout, false, "(objectClass=subschema)", []string{"attributeTypes", "objectClasses"}, nil))
	if err != nil || len(res.Entries) == 0 {
		return parseSchema(nil, nil)
	}
	e := res.Entries[0]
	return parseSchema(e.GetAttributeValues("attributeTypes"), e.GetAttributeValues("objectClasses"))
}
