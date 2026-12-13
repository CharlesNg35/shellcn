package ldap

import (
	"fmt"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// memberAttrs are the attributes groups list their members in: DNs for
// groupOfNames/AD groups and groupOfUniqueNames, uids for posixGroup.
var memberAttrs = []string{"member", "uniqueMember", "memberUid"}

func groupMembers(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dn, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	res, err := s.conn.Search(ldapv3.NewSearchRequest(dn, ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, int(s.opts.Timeout.Seconds()), false, "(objectClass=*)", memberAttrs, nil))
	if err != nil {
		return nil, ldapErr(err)
	}
	rows := []plugin.TableRow{}
	if len(res.Entries) > 0 {
		for _, attr := range res.Entries[0].Attributes {
			for _, v := range attr.Values {
				name := v
				if !strings.EqualFold(attr.Name, "memberUid") {
					name = rdnOf(v)
				}
				rows = append(rows, plugin.TableRow{"member": v, "name": name, "attribute": attr.Name, "readOnly": s.opts.ReadOnly})
			}
		}
	}
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "name"})
}

func memberAddSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Member", Fields: []plugin.Field{
		{Key: "member", Label: "Member DN", Type: plugin.FieldAutocomplete, Required: true, OptionsSource: &plugin.DataSource{RouteID: "ldap.entries.options"}, Help: "Search by name; the entry is added to this group. posixGroup members are stored by uid."},
	}}}}
}

func addMember(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	group, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	var req struct {
		Member string `json:"member" validate:"required"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	member := strings.TrimSpace(req.Member)
	if err := validateDN(member, "member DN"); err != nil {
		return nil, fieldError("member", "Pick an entry; the value must be a DN.")
	}
	entry, err := lookupEntry(s, group)
	if err != nil {
		return nil, err
	}
	attr, value, err := memberValue(s, entry.GetAttributeValues("objectClass"), member)
	if err != nil {
		return nil, err
	}
	m := ldapv3.NewModifyRequest(group, nil)
	m.Add(attr, []string{value})
	if err := s.conn.Modify(m); err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultAttributeOrValueExists) {
			return nil, plugin.Explain(plugin.ErrAlreadyExists, "%s is already a member.", rdnOf(member))
		}
		return nil, ldapErr(err)
	}
	return actionResult{OK: true}, nil
}

// memberValue picks the attribute a group's class stores members in.
func memberValue(s *Session, classes []string, member string) (string, string, error) {
	has := func(name string) bool {
		for _, c := range classes {
			if strings.EqualFold(c, name) {
				return true
			}
		}
		return false
	}
	switch {
	case has("groupOfUniqueNames"):
		return "uniqueMember", member, nil
	case has("groupOfNames") || has("group"):
		return "member", member, nil
	case has("posixGroup"):
		target, err := lookupEntry(s, member)
		if err != nil {
			return "", "", err
		}
		uid := target.GetAttributeValue("uid")
		if uid == "" {
			return "", "", plugin.Explain(plugin.ErrInvalidInput, "%s has no uid, which a posixGroup member needs.", rdnOf(member))
		}
		return "memberUid", uid, nil
	}
	return "", "", plugin.Explain(plugin.ErrInvalidInput, "This entry is not a group (groupOfNames, groupOfUniqueNames, posixGroup or group).")
}

func removeMember(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	if err := ensureWritable(s); err != nil {
		return nil, err
	}
	group, err := dnParam(rc)
	if err != nil {
		return nil, err
	}
	member := rc.ParamOrQuery("member")
	attr := rc.ParamOrQuery("attribute")
	if member == "" || !isMemberAttr(attr) {
		return nil, fmt.Errorf("%w: member and attribute are required", plugin.ErrInvalidInput)
	}
	m := ldapv3.NewModifyRequest(group, nil)
	m.Delete(attr, []string{member})
	if err := s.conn.Modify(m); err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultObjectClassViolation) {
			return nil, plugin.Explain(plugin.ErrConflict, "This is the group's last member, and its object class requires at least one. Add another member first, or delete the group.")
		}
		return nil, ldapErr(err)
	}
	return actionResult{OK: true}, nil
}

func isMemberAttr(attr string) bool {
	for _, a := range memberAttrs {
		if strings.EqualFold(a, attr) {
			return true
		}
	}
	return false
}

// memberOf lists the groups that name this entry, by DN or by uid.
func memberOf(rc *plugin.RequestContext) (any, error) {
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
	esc := ldapv3.EscapeFilter(entry.DN)
	filter := fmt.Sprintf("(|(member=%s)(uniqueMember=%s)", esc, esc)
	if uid := entry.GetAttributeValue("uid"); uid != "" {
		filter += fmt.Sprintf("(memberUid=%s)", ldapv3.EscapeFilter(uid))
	}
	filter += ")"
	groups, err := search(rc.Ctx, s, s.opts.BaseDN, ldapv3.ScopeWholeSubtree, filter, structAttrs)
	if err != nil {
		return nil, err
	}
	rows := make([]plugin.TableRow, 0, len(groups))
	for _, g := range groups {
		rows = append(rows, entryRow(g, s.opts.ReadOnly, s.opts.BaseDN))
	}
	return plugin.PageRows(rc, rows, plugin.SortKey{Field: "name"})
}
