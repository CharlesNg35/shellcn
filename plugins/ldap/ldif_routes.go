package ldap

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	scopeEntry   = "entry"
	scopeSubtree = "subtree"
	// maxImportBytes bounds an LDIF import held in memory.
	maxImportBytes = 32 << 20
)

func entryLDIF(rc *plugin.RequestContext) (any, error) {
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
	var b bytes.Buffer
	writeLDIFEntry(&b, entry)
	return plugin.TableRow{"name": rdnOf(entry.DN), "dn": entry.DN, "definition": b.String()}, nil
}

// ldifExportURL answers the export form with a download link, so the browser
// streams the file instead of the dialog holding it.
func ldifExportURL(rc *plugin.RequestContext) (any, error) {
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	scope := scopeSubtree
	if rc.ParamOrQuery("scope") == scopeEntry {
		scope = scopeEntry
	}
	prefix := strings.TrimSuffix(rc.ProxyPrefix(), "/proxy")
	if prefix == "" {
		return nil, fmt.Errorf("%w: connection route prefix is unavailable", plugin.ErrInvalidInput)
	}
	q := url.Values{}
	q.Set("p.dn", dn)
	q.Set("p.scope", scope)
	return plugin.TableRow{"url": prefix + "/x/" + url.PathEscape("ldap.ldif.download") + "?" + q.Encode()}, nil
}

func ldifDownload(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	scope := ldapv3.ScopeWholeSubtree
	if rc.ParamOrQuery("scope") == scopeEntry {
		scope = ldapv3.ScopeBaseObject
	}
	entries, err := searchLimit(s, dn, scope, "(objectClass=*)", []string{"*"}, browseCap)
	if err != nil {
		return nil, err
	}
	sortParentsFirst(entries)
	body := entriesLDIF(entries)
	return plugin.Download{
		Name:    ldifFileName(dn),
		MIME:    "text/plain; charset=utf-8",
		Size:    int64(len(body)),
		ModTime: time.Now(),
		Body:    io.NopCloser(bytes.NewReader(body)),
	}, nil
}

func ldifFileName(dn string) string {
	name := strings.Map(func(r rune) rune {
		if r == '=' || r == ',' || r == ' ' || r == '/' || r == '\\' {
			return '_'
		}
		return r
	}, rdnOf(dn))
	if name == "" {
		name = "directory"
	}
	return name + ".ldif"
}

// sortParentsFirst orders entries so an import adds each parent before its
// children.
func sortParentsFirst(entries []*ldapv3.Entry) {
	sortStable(entries, func(a, b *ldapv3.Entry) bool { return dnDepth(a.DN) < dnDepth(b.DN) })
}

func ldifImportSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "LDIF", Fields: []plugin.Field{
		{Key: "file", Label: "LDIF file", Type: plugin.FieldFile, Help: "A .ldif file of content records (entries to add) or change records (add, modify, delete, modrdn)."},
		{Key: "ldif", Label: "Or paste LDIF", Type: plugin.FieldTextarea, Placeholder: "dn: uid=jdoe,ou=people,dc=example,dc=org\nchangetype: modify\nreplace: mail\nmail: jdoe@example.org\n-"},
		{Key: "continue_on_error", Label: "Continue after a failed record", Type: plugin.FieldToggle, Default: false, Help: "Off: stop at the first failure, so later records that depend on it are not applied."},
	}}}}
}

type importResult struct {
	Applied int            `json:"applied"`
	Failed  int            `json:"failed"`
	Skipped int            `json:"skipped"`
	Records []importRecord `json:"records"`
	Message string         `json:"message"`
}

type importRecord struct {
	Line       int    `json:"line"`
	DN         string `json:"dn"`
	ChangeType string `json:"changeType"`
	Error      string `json:"error,omitempty"`
}

func ldifImport(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		LDIF            string `json:"ldif"`
		ContinueOnError bool   `json:"continue_on_error"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	data, err := importSource(rc, req.LDIF)
	if err != nil {
		return nil, err
	}
	records, err := parseLDIF(bytes.NewReader(data))
	if err != nil {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "The LDIF could not be read: %v. Nothing was changed.", err)
	}
	if len(records) == 0 {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "The LDIF has no records.")
	}
	out := importResult{Records: make([]importRecord, 0, len(records))}
	for i, rec := range records {
		r := importRecord{Line: rec.Line, DN: rec.DN, ChangeType: rec.ChangeType}
		if err := applyRecord(s, rec); err != nil {
			r.Error = plugin.UserMessage(ldapErr(err))
			out.Failed++
			out.Records = append(out.Records, r)
			if !req.ContinueOnError {
				out.Skipped = len(records) - i - 1
				break
			}
			continue
		}
		out.Applied++
		out.Records = append(out.Records, r)
	}
	out.Message = importSummary(out)
	if out.Applied == 0 && out.Failed > 0 {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "%s", out.Message)
	}
	return out, nil
}

func importSummary(r importResult) string {
	msg := fmt.Sprintf("%d %s applied", r.Applied, plural(r.Applied, "record", "records"))
	if r.Failed > 0 {
		first := ""
		for _, rec := range r.Records {
			if rec.Error != "" {
				first = fmt.Sprintf(" First failure, line %d (%s): %s", rec.Line, rec.DN, rec.Error)
				break
			}
		}
		msg += fmt.Sprintf(", %d failed", r.Failed)
		if r.Skipped > 0 {
			msg += fmt.Sprintf(", %d not tried", r.Skipped)
		}
		msg += "." + first
	} else {
		msg += "."
	}
	return msg
}

func plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
}

func importSource(rc *plugin.RequestContext, text string) ([]byte, error) {
	files := rc.Uploads("file")
	if len(files) > 1 {
		return nil, fieldError("file", "Choose one LDIF file.")
	}
	if len(files) == 1 {
		if strings.TrimSpace(text) != "" {
			return nil, fieldError("ldif", "Use either a file or pasted LDIF, not both.")
		}
		f, err := files[0].Open()
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		data, err := io.ReadAll(io.LimitReader(f, maxImportBytes+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxImportBytes {
			return nil, fieldError("file", "The file is larger than 32 MiB; split it.")
		}
		return data, nil
	}
	if strings.TrimSpace(text) == "" {
		return nil, fieldError("ldif", "Choose an LDIF file or paste LDIF.")
	}
	return []byte(text), nil
}

func applyRecord(s *Session, rec ldifRecord) error {
	switch rec.ChangeType {
	case "add":
		req := ldapv3.NewAddRequest(rec.DN, nil)
		for _, a := range groupAttrs(rec.Attrs) {
			req.Attribute(a.name, a.values)
		}
		return s.conn.Add(req)
	case "delete":
		return s.conn.Del(ldapv3.NewDelRequest(rec.DN, nil))
	case "modrdn", "moddn":
		return s.conn.ModifyDN(ldapv3.NewModifyDNRequest(rec.DN, rec.NewRDN, rec.DeleteOld, rec.NewSuperior))
	case "modify":
		req := ldapv3.NewModifyRequest(rec.DN, nil)
		for _, m := range rec.Mods {
			values := make([]string, len(m.Values))
			for i, v := range m.Values {
				values[i] = string(v)
			}
			switch m.Op {
			case "add":
				req.Add(m.Name, values)
			case "delete":
				req.Delete(m.Name, values)
			case "replace":
				req.Replace(m.Name, values)
			}
		}
		return s.conn.Modify(req)
	}
	return fmt.Errorf("%w: unknown changetype %q", plugin.ErrInvalidInput, rec.ChangeType)
}

type groupedAttr struct {
	name   string
	values []string
}

// groupAttrs folds repeated "name: value" lines into one multi-valued
// attribute, keeping first-seen order.
func groupAttrs(attrs []ldifAttr) []groupedAttr {
	var out []groupedAttr
	index := map[string]int{}
	for _, a := range attrs {
		key := strings.ToLower(a.Name)
		i, ok := index[key]
		if !ok {
			i = len(out)
			index[key] = i
			out = append(out, groupedAttr{name: a.Name})
		}
		out[i].values = append(out[i].values, string(a.Value))
	}
	return out
}
