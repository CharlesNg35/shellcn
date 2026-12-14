package ldap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/plugins/shared/natsort"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

type actionResult struct {
	OK bool `json:"ok"`
}

// attrMutation is the uniform body the editable grid sends for attribute
// changes: insert {values:{attribute,value}}, update {key:{attribute},
// values:{value}}, delete {key:{attribute}}.
type attrMutation struct {
	Key    map[string]any `json:"key"`
	Values map[string]any `json:"values"`
}

func routes() []plugin.Route {
	return []plugin.Route{
		{ID: "ldap.tree.root", Method: plugin.MethodGet, Path: "/tree/root", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.tree.root", Handle: treeRoot},
		{ID: "ldap.tree.children", Method: plugin.MethodGet, Path: "/tree/children", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.tree.children", Handle: treeChildren},

		{ID: "ldap.entries.search", Method: plugin.MethodGet, Path: "/entries", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entries.search", Handle: searchEntries},
		{ID: "ldap.entry.children", Method: plugin.MethodGet, Path: "/entries/children", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.children", Handle: childEntries},
		{ID: "ldap.entries.options", Method: plugin.MethodGet, Path: "/entries/options", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entries.options", Handle: entryOptions},
		{ID: "ldap.entry.overview", Method: plugin.MethodGet, Path: "/entries/overview", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.overview", Handle: entryOverview},
		{ID: "ldap.entry.attributes", Method: plugin.MethodGet, Path: "/entries/attributes", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.attributes", Handle: entryAttributes},
		{ID: "ldap.entry.ldif", Method: plugin.MethodGet, Path: "/entries/ldif", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.ldif", Handle: entryLDIF},

		{ID: "ldap.entry.attr.add", Method: plugin.MethodPost, Path: "/entries/attributes/add", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.attr.add", Handle: addAttribute},
		{ID: "ldap.entry.attr.update", Method: plugin.MethodPatch, Path: "/entries/attributes", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.attr.update", Handle: updateAttribute},
		{ID: "ldap.entry.attr.delete", Method: plugin.MethodDelete, Path: "/entries/attributes", Permission: permEntriesWrite, Risk: plugin.RiskDestructive, AuditEvent: "ldap.entry.attr.delete", Handle: deleteAttribute},

		{ID: "ldap.entry.add", Method: plugin.MethodPost, Path: "/entries", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.add", Input: entryAddSchema(), Handle: addEntry},
		{ID: "ldap.entry.rename", Method: plugin.MethodPost, Path: "/entries/rename", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.rename", Input: entryRenameSchema(), Handle: renameEntry},
		{ID: "ldap.entry.delete", Method: plugin.MethodDelete, Path: "/entries", Permission: permEntriesDelete, Risk: plugin.RiskDestructive, AuditEvent: "ldap.entry.delete", Handle: deleteEntry},
		{ID: "ldap.entry.delete_subtree", Method: plugin.MethodDelete, Path: "/entries/subtree", Permission: permEntriesDelete, Risk: plugin.RiskDestructive, Critical: true, ConfirmTarget: plugin.ConfirmParam("dn"), AuditEvent: "ldap.entry.delete_subtree", Handle: deleteSubtree},

		{ID: "ldap.entry.objectclass.add", Method: plugin.MethodPost, Path: "/entries/object-classes", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.objectclass.add", Input: objectClassAddSchema(), Handle: addObjectClass},
		{ID: "ldap.schema.classes", Method: plugin.MethodGet, Path: "/schema/object-classes", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.schema.classes", Handle: schemaClasses},

		{ID: "ldap.entry.members", Method: plugin.MethodGet, Path: "/entries/members", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.members", Handle: groupMembers},
		{ID: "ldap.entry.member_of", Method: plugin.MethodGet, Path: "/entries/member-of", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.entry.member_of", Handle: memberOf},
		{ID: "ldap.entry.member.add", Method: plugin.MethodPost, Path: "/entries/members", Permission: permEntriesWrite, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.member.add", Input: memberAddSchema(), Handle: addMember},
		{ID: "ldap.entry.member.remove", Method: plugin.MethodDelete, Path: "/entries/members", Permission: permEntriesWrite, Risk: plugin.RiskDestructive, AuditEvent: "ldap.entry.member.remove", Handle: removeMember},

		{ID: "ldap.entry.password", Method: plugin.MethodPost, Path: "/entries/password", Permission: permEntriesPassword, Risk: plugin.RiskWrite, AuditEvent: "ldap.entry.password", Input: passwordSchema(), Handle: setPassword},

		{ID: "ldap.ldif.export", Method: plugin.MethodGet, Path: "/ldif/export", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.ldif.export", Handle: ldifExportURL},
		{ID: "ldap.ldif.download", Method: plugin.MethodGet, Path: "/ldif/download", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.ldif.download", Handle: ldifDownload},
		{ID: "ldap.ldif.import", Method: plugin.MethodPost, Path: "/ldif/import", Permission: permEntriesWrite, Risk: plugin.RiskDestructive, Critical: true, ConfirmTarget: plugin.ConfirmConnection, AuditEvent: "ldap.ldif.import", Input: ldifImportSchema(), Handle: ldifImport},

		{ID: "ldap.server.info", Method: plugin.MethodGet, Path: "/server", Permission: permEntriesRead, Risk: plugin.RiskSafe, AuditEvent: "ldap.server.info", Handle: serverInfo},
	}
}

func entryAddSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Entry", Fields: []plugin.Field{
		{Key: "rdn", Label: "RDN", Type: plugin.FieldText, Required: true, Placeholder: "uid=jdoe", Help: "Relative DN of the new entry, e.g. uid=jdoe or cn=Engineers.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[^=]+=.+$`, Message: "Use attribute=value, for example uid=jdoe."}}},
		{Key: "object_class", Label: "Object classes", Type: plugin.FieldArray, Required: true, Default: []string{"top"}, MinItems: 1, ItemLabel: "Object class", AddLabel: "Add object class", Item: &plugin.Field{Type: plugin.FieldAutocomplete, Options: commonObjectClassOptions()}},
		{Key: "attributes", Label: "Attributes", Type: plugin.FieldMap, KeyLabel: "Attribute", KeyPlaceholder: "cn", AddLabel: "Add attribute", Help: "Add required attributes for the selected object classes. The RDN attribute is added automatically when omitted.", Item: &plugin.Field{Type: plugin.FieldArray, ItemLabel: "Value", MinItems: 1, Item: &plugin.Field{Type: plugin.FieldText}}},
	}}}}
}

func entryRenameSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Rename / move", Fields: []plugin.Field{
		{Key: "new_rdn", Label: "New RDN", Type: plugin.FieldText, Required: true, Default: "${resource.name}", Placeholder: "uid=johndoe", Help: "New relative DN for the entry.", Validators: []plugin.Validator{{Type: plugin.ValidatorRegex, Value: `^[^=]+=.+$`, Message: "Use attribute=value, for example uid=johndoe."}}},
		{Key: "new_superior", Label: "New parent DN", Type: plugin.FieldAutocomplete, OptionsSource: &plugin.DataSource{RouteID: "ldap.entries.options"}, Help: "Move the entry under this parent DN. Leave empty to rename in place."},
		{Key: "delete_old_rdn", Label: "Delete old RDN", Type: plugin.FieldToggle, Default: true, Help: "Remove the previous RDN attribute value after the rename."},
	}}}}
}

func commonObjectClassOptions() []plugin.Option {
	values := []string{
		"top",
		"domain",
		"dcObject",
		"organization",
		"organizationalUnit",
		"container",
		"person",
		"organizationalPerson",
		"inetOrgPerson",
		"user",
		"group",
		"groupOfNames",
		"groupOfUniqueNames",
		"posixAccount",
		"posixGroup",
		"device",
		"computer",
	}
	options := make([]plugin.Option, 0, len(values))
	for _, value := range values {
		options = append(options, plugin.Option{Label: value, Value: value})
	}
	return options
}

// --- session helpers ----------------------------------------------------

func ldapSession(rc *plugin.RequestContext) (*Session, error) {
	s, err := unwrap(rc.Session)
	if err != nil {
		return nil, err
	}
	if err := s.ensureOpen(); err != nil {
		return nil, err
	}
	return s, nil
}

func dnParam(rc *plugin.RequestContext) (string, error) {
	dn := strings.TrimSpace(rc.ParamOrQuery("dn"))
	if dn == "" {
		return "", fmt.Errorf("%w: dn is required", plugin.ErrInvalidInput)
	}
	return dn, nil
}

func ensureWritable(s *Session) error {
	return plugin.CheckWritable(s.opts.ReadOnly)
}

// --- tree ---------------------------------------------------------------

func treeRoot(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	entry, err := lookupEntry(s, s.opts.BaseDN)
	if err != nil {
		return nil, err
	}
	node := treeNode(entry, s.opts.ReadOnly, s.opts.BaseDN)
	total := 1
	return plugin.Page[plugin.TreeNode]{Items: []plugin.TreeNode{node}, Total: &total}, nil
}

func treeChildren(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	entries, err := s.children(rc.Ctx, dn)
	if errors.Is(err, plugin.ErrNotFound) {
		// A branch deleted since the tree last loaded simply has no children.
		entries, err = nil, nil
	}
	if err != nil {
		return nil, err
	}
	start, err := plugin.OffsetCursor(req.Cursor)
	if err != nil {
		return nil, err
	}
	total := len(entries)
	start = min(start, total)
	end := min(start+req.Limit, total)
	nodes := make([]plugin.TreeNode, 0, end-start)
	for _, entry := range entries[start:end] {
		nodes = append(nodes, treeNode(entry, s.opts.ReadOnly, s.opts.BaseDN))
	}
	next := ""
	if end < total {
		next = strconv.Itoa(end)
	}
	return plugin.Page[plugin.TreeNode]{Items: nodes, NextCursor: next, Total: &total}, nil
}

// browseCap bounds one level of the tree. It is well above the per-search
// size limit, which suits searches but not browsing a 1,200-user OU.
const browseCap = 10000

// children lists one level, ordered by RDN the way people read it
// (user2 before user10).
func (s *Session) children(ctx context.Context, dn string) ([]*ldapv3.Entry, error) {
	entries, err := searchLimit(ctx, s, dn, ldapv3.ScopeSingleLevel, "(objectClass=*)", structAttrs, max(browseCap, s.opts.SizeLimit))
	if err != nil {
		return nil, err
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return natsort.Less(strings.ToLower(rdnOf(entries[i].DN)), strings.ToLower(rdnOf(entries[j].DN)))
	})
	return entries, nil
}

// --- entry lists --------------------------------------------------------

func searchEntries(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	base := strings.TrimSpace(rc.ParamOrQuery("base"))
	if base == "" {
		base = s.opts.BaseDN
	}
	if err := validateDN(base, "base DN"); err != nil {
		return nil, err
	}
	filter, err := searchFilter(req.Search())
	if err != nil {
		return nil, err
	}
	entries, err := search(rc.Ctx, s, base, ldapv3.ScopeWholeSubtree, filter, structAttrs)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, entryRow(entry, s.opts.ReadOnly, s.opts.BaseDN))
	}
	return paginate(rc, rows)
}

func childEntries(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	entries, err := s.children(rc.Ctx, dn)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, entryRow(entry, s.opts.ReadOnly, s.opts.BaseDN))
	}
	return plugin.PageRows(rc, rows)
}

func entryOptions(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	req, err := rc.Page()
	if err != nil {
		return nil, err
	}
	base := strings.TrimSpace(rc.ParamOrQuery("base"))
	if base == "" {
		base = s.opts.BaseDN
	}
	if err := validateDN(base, "base DN"); err != nil {
		return nil, err
	}
	filter, err := searchFilter(req.Search())
	if err != nil {
		return nil, err
	}
	entries, err := search(rc.Ctx, s, base, ldapv3.ScopeWholeSubtree, filter, structAttrs)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, plugin.TableRow{
			"value": entry.DN,
			"label": entry.DN,
			"name":  rdnOf(entry.DN),
			"dn":    entry.DN,
		})
	}
	return paginate(rc, rows)
}

func entryOverview(rc *plugin.RequestContext) (any, error) {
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
	out := entryRow(entry, s.opts.ReadOnly, s.opts.BaseDN)
	out["attributeCount"] = len(entry.Attributes)
	return out, nil
}

// --- attribute mutations ------------------------------------------------

func mutationContext(rc *plugin.RequestContext) (*Session, string, attrMutation, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, "", attrMutation{}, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, "", attrMutation{}, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, "", attrMutation{}, err
	}
	var m attrMutation
	if err := rc.Bind(&m); err != nil {
		return nil, "", attrMutation{}, err
	}
	return s, dn, m, nil
}

// --- entry lifecycle ----------------------------------------------------

func addEntry(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	parent := strings.TrimSpace(rc.ParamOrQuery("parent"))
	if parent == "" {
		parent = s.opts.BaseDN
	}
	if err := validateDN(parent, "parent DN"); err != nil {
		return nil, err
	}
	var req struct {
		RDN         string         `json:"rdn" validate:"required"`
		ObjectClass any            `json:"object_class" validate:"required"`
		Attributes  map[string]any `json:"attributes"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	rdn := strings.TrimSpace(req.RDN)
	if err := validateRDN(rdn, "RDN"); err != nil {
		return nil, err
	}
	attrName, attrValue, _ := strings.Cut(rdn, "=")
	add := ldapv3.NewAddRequest(rdn+","+parent, nil)
	objectClasses := stringList(req.ObjectClass)
	if len(objectClasses) == 0 {
		return nil, fmt.Errorf("%w: at least one object class is required", plugin.ErrInvalidInput)
	}
	add.Attribute("objectClass", objectClasses)
	merged := map[string][]string{}
	for name, values := range req.Attributes {
		merged[strings.ToLower(name)] = attributeValues(values)
	}
	for name, values := range req.Attributes {
		if strings.EqualFold(name, "objectClass") {
			continue
		}
		add.Attribute(name, attributeValues(values))
	}
	if _, exists := merged[strings.ToLower(attrName)]; !exists {
		add.Attribute(strings.TrimSpace(attrName), []string{strings.TrimSpace(attrValue)})
	}
	if err := s.conn.Add(add); err != nil {
		return nil, ldapErr(err)
	}
	return actionResult{OK: true}, nil
}

func renameEntry(rc *plugin.RequestContext) (any, error) {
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
		NewRDN       string `json:"new_rdn" validate:"required"`
		NewSuperior  string `json:"new_superior"`
		DeleteOldRDN bool   `json:"delete_old_rdn"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	newRDN := strings.TrimSpace(req.NewRDN)
	if err := validateRDN(newRDN, "new RDN"); err != nil {
		return nil, err
	}
	newSuperior := strings.TrimSpace(req.NewSuperior)
	if err := validateOptionalDN(newSuperior, "new parent DN"); err != nil {
		return nil, err
	}
	move := ldapv3.NewModifyDNRequest(dn, newRDN, req.DeleteOldRDN, newSuperior)
	if err := s.conn.ModifyDN(move); err != nil {
		return nil, ldapErr(err)
	}
	return actionResult{OK: true}, nil
}

// --- LDAP helpers -------------------------------------------------------

// structAttrs are the lightweight attributes needed to render tree nodes and
// table rows without fetching every value of every entry.
var structAttrs = []string{"objectClass", "hasSubordinates"}

// search runs a paged LDAP search bounded by the connection's size limit. The
// Simple Paged Results control lets it page past per-request server caps (e.g.
// Active Directory's default MaxPageSize of 1000); the control is non-critical,
// so directories that don't support it just return one bounded page. Paging
// stops once the size limit is reached.
func search(ctx context.Context, s *Session, base string, scope int, filter string, attrs []string) ([]*ldapv3.Entry, error) {
	return searchLimit(ctx, s, base, scope, filter, attrs, s.opts.SizeLimit)
}

// searchLimit runs one paged search. Paged searches on a session take turns
// (see Session.paged); a request cancelled while waiting gives up its turn,
// and one cancelled between pages abandons the server's cursor and stops.
func searchLimit(ctx context.Context, s *Session, base string, scope int, filter string, attrs []string, limit int) ([]*ldapv3.Entry, error) {
	pageSize := s.opts.PageSize
	if pageSize <= 0 || pageSize > limit {
		pageSize = limit
	}
	timeout := int(s.opts.Timeout.Seconds())
	release, err := s.acquirePaged(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	paging := ldapv3.NewControlPaging(uint32(pageSize))
	var entries []*ldapv3.Entry
	for {
		req := ldapv3.NewSearchRequest(base, scope, ldapv3.NeverDerefAliases, limit, timeout, false, filter, attrs, []ldapv3.Control{paging})
		res, err := s.conn.Search(req)
		if res != nil {
			entries = append(entries, res.Entries...)
		}
		if err != nil {
			// A size-limit cut-off still yields the entries gathered so far.
			if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultSizeLimitExceeded) {
				break
			}
			return nil, ldapErr(err)
		}
		if len(entries) >= limit {
			abandonPaging(s, base, scope, filter, attrs, timeout, res)
			break
		}
		cookie := pagingCookie(res)
		if len(cookie) == 0 {
			break
		}
		if err := ctx.Err(); err != nil {
			abandonPaging(s, base, scope, filter, attrs, timeout, res)
			return nil, err
		}
		paging.SetCookie(cookie)
	}
	if len(entries) > limit {
		entries = entries[:limit]
	}
	return entries, nil
}

func pagingCookie(res *ldapv3.SearchResult) []byte {
	if res == nil {
		return nil
	}
	if ctrl, ok := ldapv3.FindControl(res.Controls, ldapv3.ControlTypePaging).(*ldapv3.ControlPaging); ok && ctrl != nil {
		return ctrl.Cookie
	}
	return nil
}

// abandonPaging best-effort releases a paged-search cursor we stopped consuming
// early (a final request with page size 0), so the server doesn't keep it open.
func abandonPaging(s *Session, base string, scope int, filter string, attrs []string, timeout int, res *ldapv3.SearchResult) {
	cookie := pagingCookie(res)
	if len(cookie) == 0 {
		return
	}
	stop := ldapv3.NewControlPaging(0)
	stop.SetCookie(cookie)
	req := ldapv3.NewSearchRequest(base, scope, ldapv3.NeverDerefAliases, 1, timeout, false, filter, attrs, []ldapv3.Control{stop})
	_, _ = s.conn.Search(req)
}

func lookupEntry(s *Session, dn string) (*ldapv3.Entry, error) {
	req := ldapv3.NewSearchRequest(dn, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, int(s.opts.Timeout.Seconds()), false, "(objectClass=*)", []string{"*", "hasSubordinates"}, nil)
	res, err := s.conn.Search(req)
	if err != nil {
		return nil, ldapErr(err)
	}
	if len(res.Entries) == 0 {
		return nil, plugin.ErrNotFound
	}
	return res.Entries[0], nil
}

func treeNode(entry *ldapv3.Entry, readOnly bool, base string) plugin.TreeNode {
	classes := entry.GetAttributeValues("objectClass")
	leaf := strings.EqualFold(entry.GetAttributeValue("hasSubordinates"), "FALSE")
	entryType := entryTypeForEntry(classes)
	node := plugin.TreeNode{
		Key:   entry.DN,
		Label: rdnOf(entry.DN),
		Icon:  iconForEntry(classes),
		Ref:   entryRef(entry.DN),
		Leaf:  leaf,
		Data: map[string]any{
			"readOnly":    readOnly,
			"dn":          entry.DN,
			"name":        rdnOf(entry.DN),
			"parent":      parentOf(entry.DN),
			"entryType":   entryType,
			"objectClass": strings.Join(classes, ", "),
			"hasChildren": !leaf,
			"icon":        iconForEntry(classes).Value,
			"isBase":      strings.EqualFold(entry.DN, base),
		},
	}
	if !leaf {
		node.ChildrenSource = &plugin.DataSource{RouteID: "ldap.tree.children", Params: map[string]string{"dn": entry.DN}}
	}
	return node
}

func entryRow(entry *ldapv3.Entry, readOnly bool, base string) plugin.TableRow {
	ref := entryRef(entry.DN)
	classes := entry.GetAttributeValues("objectClass")
	hasChildren := !strings.EqualFold(entry.GetAttributeValue("hasSubordinates"), "FALSE")
	return plugin.TableRow{
		"name":        ref.Name,
		"dn":          entry.DN,
		"parent":      parentOf(entry.DN),
		"entryType":   entryTypeForEntry(classes),
		"objectClass": strings.Join(classes, ", "),
		"hasChildren": hasChildren,
		"icon":        iconForEntry(classes).Value,
		"readOnly":    readOnly,
		"isBase":      strings.EqualFold(entry.DN, base),
		plugin.RowRef: *ref,
	}
}

func entryRef(dn string) *plugin.ResourceIdentity {
	return &plugin.ResourceIdentity{Kind: "entry", Name: rdnOf(dn), Namespace: parentOf(dn), UID: dn}
}

func iconForEntry(classes []string) plugin.Icon {
	for _, class := range classes {
		switch strings.ToLower(class) {
		case "organizationalunit", "organization", "domain", "domaindns", "builtindomain", "dcobject", "container":
			return plugin.Lucide("folder")
		case "groupofnames", "groupofuniquenames", "posixgroup", "group":
			return plugin.Lucide("users")
		case "person", "inetorgperson", "organizationalperson", "user", "posixaccount", "foreignsecurityprincipal":
			return plugin.Lucide("user")
		case "computer", "device":
			return plugin.Lucide("monitor")
		}
	}
	return plugin.Lucide("file")
}

func entryTypeForEntry(classes []string) string {
	for _, class := range classes {
		switch strings.ToLower(class) {
		case "domain", "domaindns", "dcobject":
			return "domain"
		case "organizationalunit", "organization", "container", "builtindomain":
			return "container"
		case "groupofnames", "groupofuniquenames", "posixgroup", "group":
			return "group"
		case "person", "inetorgperson", "organizationalperson", "user", "posixaccount", "foreignsecurityprincipal":
			return "person"
		case "computer", "device":
			return "computer"
		}
	}
	return "entry"
}

func rdnOf(dn string) string {
	parsed, err := ldapv3.ParseDN(strings.TrimSpace(dn))
	if err == nil && len(parsed.RDNs) > 0 {
		return parsed.RDNs[0].String()
	}
	if dn = strings.TrimSpace(dn); dn != "" {
		return strings.SplitN(dn, ",", 2)[0]
	}
	return ""
}

func parentOf(dn string) string {
	parsed, err := ldapv3.ParseDN(strings.TrimSpace(dn))
	if err == nil && len(parsed.RDNs) > 1 {
		return (&ldapv3.DN{RDNs: parsed.RDNs[1:]}).String()
	}
	parts := strings.SplitN(strings.TrimSpace(dn), ",", 2)
	if len(parts) != 2 {
		return ""
	}
	return parts[1]
}

func searchFilter(q string) (string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return "(objectClass=*)", nil
	}
	if strings.HasPrefix(q, "(") {
		if _, err := ldapv3.CompileFilter(q); err != nil {
			return "", plugin.Explain(plugin.ErrInvalidInput, "The LDAP filter is not valid: %s.", filterReason(err))
		}
		return q, nil
	}
	esc := ldapv3.EscapeFilter(q)
	return fmt.Sprintf("(|(cn=*%s*)(uid=*%s*)(ou=*%s*)(mail=*%s*)(sn=*%s*))", esc, esc, esc, esc, esc), nil
}

// filterReason keeps the parser's explanation and drops go-ldap's
// "LDAP Result Code 201 ..." prefix.
func filterReason(err error) string {
	var le *ldapv3.Error
	if errors.As(err, &le) && le.Err != nil {
		return strings.TrimSuffix(le.Err.Error(), ".")
	}
	return strings.TrimSuffix(err.Error(), ".")
}

// attributeValues parses a grid cell back into LDAP attribute values, accepting
// a JSON array, a JSON-encoded list, or a single scalar.
func attributeValues(v any) []string {
	switch t := v.(type) {
	case nil:
		return nil
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, fmt.Sprint(item))
		}
		return out
	case []string:
		return t
	case string:
		trimmed := strings.TrimSpace(t)
		if trimmed == "" {
			return nil
		}
		if strings.HasPrefix(trimmed, "[") {
			var parsed []string
			if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
				return parsed
			}
		}
		return []string{t}
	default:
		return []string{fmt.Sprint(v)}
	}
}

func stringList(raw any) []string {
	switch v := raw.(type) {
	case []string:
		return compactStrings(v)
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			out = append(out, fmt.Sprint(item))
		}
		return compactStrings(out)
	case string:
		return compactStrings(strings.Split(v, ","))
	default:
		if raw == nil {
			return nil
		}
		return compactStrings([]string{fmt.Sprint(raw)})
	}
}

func compactStrings(parts []string) []string {
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func validateOptionalDN(dn, label string) error {
	if strings.TrimSpace(dn) == "" {
		return nil
	}
	return validateDN(dn, label)
}

func validateDN(dn, label string) error {
	if _, err := ldapv3.ParseDN(strings.TrimSpace(dn)); err != nil {
		return fmt.Errorf("%w: %s is not a valid DN", plugin.ErrInvalidInput, label)
	}
	return nil
}

func validateRDN(rdn, label string) error {
	parsed, err := ldapv3.ParseDN(strings.TrimSpace(rdn))
	if err != nil || len(parsed.RDNs) != 1 {
		return fmt.Errorf("%w: %s must be a valid relative DN", plugin.ErrInvalidInput, label)
	}
	return nil
}

func ldapErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNoSuchObject):
		return plugin.ErrNotFound
	case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultEntryAlreadyExists):
		return fmt.Errorf("%w: entry already exists", plugin.ErrAlreadyExists)
	case ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultInsufficientAccessRights):
		return fmt.Errorf("%w: insufficient access rights", plugin.ErrForbidden)
	default:
		return fmt.Errorf("%w: %w", plugin.ErrUnavailable, err)
	}
}

// --- paging -------------------------------------------------------------

// paginate pages rows the directory already matched against the search term, so
// only column filters and sort apply here.
func paginate(rc *plugin.RequestContext, rows []plugin.TableRow) (plugin.Page[plugin.TableRow], error) {
	req, err := rc.Page()
	if err != nil {
		return plugin.Page[plugin.TableRow]{}, err
	}
	rows = plugin.SortRows(plugin.WhereRows(rows, req.Where), req.Sort)
	return plugin.SliceRows(rows, req)
}
