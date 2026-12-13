package ldap

import (
	"bytes"
	"errors"
	"fmt"
	"sort"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func ldifImportSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "LDIF", Fields: []plugin.Field{
		{Key: "file", Label: "LDIF file", Type: plugin.FieldFile, Help: "A .ldif file of content records (entries to add) or change records (add, modify, delete, modrdn). Every record is checked first; nothing is applied if any is invalid or not permitted, and applying stops at the first record the server refuses."},
		{Key: "ldif", Label: "Or paste LDIF", Type: plugin.FieldTextarea, Placeholder: "dn: uid=jdoe,ou=people,dc=example,dc=org\nchangetype: modify\nreplace: mail\nmail: jdoe@example.org\n-"},
	}}}}
}

// passwordAttributes are written only with the password permission, as
// through the set-password route.
var passwordAttributes = map[string]bool{
	"userpassword": true, "unicodepwd": true, "authpassword": true,
	"sambantpassword": true, "sambalmpassword": true,
}

const (
	permEntriesRead     = "ldap.entries.read"
	permEntriesWrite    = "ldap.entries.write"
	permEntriesDelete   = "ldap.entries.delete"
	permEntriesPassword = "ldap.entries.password"
)

// need is a permission a record requires, with the same risk the matching
// single-entry route declares.
type need struct {
	permission string
	risk       plugin.RiskLevel
	what       string
}

var (
	needWrite    = need{permEntriesWrite, plugin.RiskWrite, "adding and changing entries"}
	needRename   = need{permEntriesWrite, plugin.RiskWrite, "renaming and moving entries"}
	needAttrDel  = need{permEntriesWrite, plugin.RiskDestructive, "removing attribute values"}
	needDelete   = need{permEntriesDelete, plugin.RiskDestructive, "deleting entries"}
	needPassword = need{permEntriesPassword, plugin.RiskWrite, "setting passwords"}
)

func recordNeeds(rec ldifRecord) []need {
	switch rec.ChangeType {
	case "delete":
		return []need{needDelete}
	case "modrdn", "moddn":
		return []need{needRename}
	case "add":
		out := []need{needWrite}
		for _, a := range rec.Attrs {
			if passwordAttributes[strings.ToLower(a.Name)] {
				return append(out, needPassword)
			}
		}
		return out
	case "modify":
		out := []need{needWrite}
		pw, del := false, false
		for _, m := range rec.Mods {
			pw = pw || passwordAttributes[strings.ToLower(m.Name)]
			del = del || m.Op == "delete" || (m.Op == "replace" && len(m.Values) == 0)
		}
		if del {
			out = append(out, needAttrDel)
		}
		if pw {
			out = append(out, needPassword)
		}
		return out
	}
	return nil
}

// checkRecord validates what the server would otherwise refuse halfway: DN
// syntax and the rename target.
func checkRecord(rec ldifRecord) error {
	if _, err := ldapv3.ParseDN(rec.DN); err != nil || strings.TrimSpace(rec.DN) == "" {
		return fmt.Errorf("the DN %q is not valid", rec.DN)
	}
	switch rec.ChangeType {
	case "add", "delete", "modify":
	case "modrdn", "moddn":
		if _, err := ldapv3.ParseDN(rec.NewRDN); err != nil || strings.TrimSpace(rec.NewRDN) == "" {
			return fmt.Errorf("the new RDN %q is not valid", rec.NewRDN)
		}
		if rec.NewSuperior != "" {
			if _, err := ldapv3.ParseDN(rec.NewSuperior); err != nil {
				return fmt.Errorf("the new superior %q is not valid", rec.NewSuperior)
			}
		}
	default:
		return fmt.Errorf("unknown changetype %q", rec.ChangeType)
	}
	return nil
}

// planImport is the dry run: every record must be well formed and permitted
// before any is applied. Each distinct permission is checked once, against
// the first record that needs it.
func planImport(rc *plugin.RequestContext, records []ldifRecord) error {
	type grant struct {
		permission string
		risk       plugin.RiskLevel
	}
	checked := map[grant]bool{}
	for _, rec := range records {
		if err := checkRecord(rec); err != nil {
			return plugin.Explain(plugin.ErrInvalidInput, "Line %d: %v. Nothing was changed.", rec.Line, err)
		}
		for _, n := range recordNeeds(rec) {
			g := grant{n.permission, n.risk}
			if checked[g] {
				continue
			}
			if err := rc.Require(n.permission, n.risk); err != nil {
				return plugin.Explain(plugin.ErrForbidden, "Line %d (%s): %s needs the %s permission, which you do not have here. Nothing was changed.", rec.Line, rec.DN, n.what, n.permission)
			}
			checked[g] = true
		}
	}
	return nil
}

// importResult reports an import per record in the shape of a per-item
// outcome: Done lists the DNs applied in order, Skipped the refused record
// (with the server's reason) followed by those not tried after it.
type importResult struct {
	plugin.PreviewOutcome
	Failed   *importFailure `json:"failed,omitempty"`
	NotTried int            `json:"notTried"`
	Message  string         `json:"message"`
}

type importFailure struct {
	Line   int    `json:"line"`
	DN     string `json:"dn"`
	Reason string `json:"reason"`
}

const notTriedReason = "not applied: an earlier record failed"

func ldifImport(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	var req struct {
		LDIF string `json:"ldif"`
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
	rc.AuditDetail("records", fmt.Sprint(len(records)))
	rc.AuditDetail("changes", changeCounts(records))
	if err := planImport(rc, records); err != nil {
		rc.AuditDetail("applied", "0")
		return nil, err
	}

	out := importResult{PreviewOutcome: plugin.PreviewOutcome{OK: true, Done: []string{}}}
	for i, rec := range records {
		if err := applyRecord(s, rec); err != nil {
			reason := plugin.UserMessage(ldapErr(err))
			out.Failed = &importFailure{Line: rec.Line, DN: rec.DN, Reason: reason}
			out.Skipped = append(out.Skipped, plugin.PreviewSkip{ID: rec.DN, Name: rec.DN, Reason: fmt.Sprintf("line %d: %s", rec.Line, reason)})
			for _, rest := range records[i+1:] {
				out.Skipped = append(out.Skipped, plugin.PreviewSkip{ID: rest.DN, Name: rest.DN, Reason: notTriedReason})
			}
			out.NotTried = len(records) - i - 1
			break
		}
		out.Done = append(out.Done, rec.DN)
	}
	out.OK = out.Failed == nil
	out.Message = importSummary(out)

	rc.AuditDetail("applied", plugin.AuditCountedList(out.Done))
	if out.Failed != nil {
		rc.AuditDetail("failed", fmt.Sprintf("line %d %s: %s", out.Failed.Line, out.Failed.DN, out.Failed.Reason))
		rc.AuditDetail("not_tried", fmt.Sprint(out.NotTried))
	}
	if len(out.Done) == 0 && out.Failed != nil {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "%s", out.Message)
	}
	return out, nil
}

func changeCounts(records []ldifRecord) string {
	counts := map[string]int{}
	for _, r := range records {
		counts[r.ChangeType]++
	}
	kinds := make([]string, 0, len(counts))
	for k := range counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	parts := make([]string, len(kinds))
	for i, k := range kinds {
		parts[i] = fmt.Sprintf("%s=%d", k, counts[k])
	}
	return strings.Join(parts, " ")
}

func importSummary(r importResult) string {
	msg := fmt.Sprintf("%d %s applied", len(r.Done), plural(len(r.Done), "record", "records"))
	if r.Failed == nil {
		return msg + "."
	}
	msg += fmt.Sprintf(". Line %d (%s) failed: %s", r.Failed.Line, r.Failed.DN, r.Failed.Reason)
	if r.NotTried > 0 {
		msg += fmt.Sprintf("; the %d %s after it %s not applied", r.NotTried, plural(r.NotTried, "record", "records"), plural(r.NotTried, "was", "were"))
	}
	return msg + "."
}

func plural(n int, one, other string) string {
	if n == 1 {
		return one
	}
	return other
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
	return errors.New("unknown changetype " + rec.ChangeType)
}
