package ldap

import (
	"sort"
	"strconv"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// maxSubtreeDelete bounds one subtree delete; larger trees are refused
// rather than half-deleted after a long run.
const maxSubtreeDelete = 5000

func sortStable(entries []*ldapv3.Entry, less func(a, b *ldapv3.Entry) bool) {
	sort.SliceStable(entries, func(i, j int) bool { return less(entries[i], entries[j]) })
}

func deleteEntry(rc *plugin.RequestContext) (any, error) {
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
	if err := s.conn.Del(ldapv3.NewDelRequest(dn, nil)); err != nil {
		if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNotAllowedOnNonLeaf) {
			return nil, plugin.Explain(plugin.ErrConflict, "%s has child entries. Delete them first, or use Delete subtree.", rdnOf(dn))
		}
		return nil, ldapErr(err)
	}
	return actionResult{OK: true}, nil
}

type subtreeResult struct {
	Deleted int    `json:"deleted"`
	Message string `json:"message"`
}

// deleteSubtree removes an entry and everything below it, deepest first, so
// each delete targets a leaf. It stops at the first failure and reports how
// far it got.
func deleteSubtree(rc *plugin.RequestContext) (any, error) {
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
	if strings.EqualFold(strings.TrimSpace(dn), strings.TrimSpace(s.opts.BaseDN)) {
		return nil, plugin.Explain(plugin.ErrForbidden, "The base DN can't be deleted from here; delete the entries below it instead.")
	}
	entries, err := searchLimit(rc.Ctx, s, dn, ldapv3.ScopeWholeSubtree, "(objectClass=*)", []string{"1.1"}, maxSubtreeDelete+1)
	if err != nil {
		return nil, err
	}
	if len(entries) > maxSubtreeDelete {
		return nil, plugin.Explain(plugin.ErrInvalidInput, "%s has more than %d entries below it. Delete its branches one at a time.", rdnOf(dn), maxSubtreeDelete)
	}
	sortStable(entries, func(a, b *ldapv3.Entry) bool { return dnDepth(a.DN) > dnDepth(b.DN) })
	deleted := 0
	for _, e := range entries {
		if err := s.conn.Del(ldapv3.NewDelRequest(e.DN, nil)); err != nil {
			if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultNoSuchObject) {
				continue
			}
			return nil, plugin.Explain(plugin.ErrConflict, "Deleted %d of %d entries, then %s failed: %s", deleted, len(entries), e.DN, plugin.UserMessage(ldapErr(err)))
		}
		deleted++
	}
	return subtreeResult{Deleted: deleted, Message: "Deleted " + strconv.Itoa(deleted) + " " + plural(deleted, "entry", "entries") + "."}, nil
}

func dnDepth(dn string) int {
	if parsed, err := ldapv3.ParseDN(dn); err == nil {
		return len(parsed.RDNs)
	}
	return strings.Count(dn, ",") + 1
}
