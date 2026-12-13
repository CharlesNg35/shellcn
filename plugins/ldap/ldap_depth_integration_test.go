package ldap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
	"github.com/charlesng35/shellcn/sdk/plugintest"
)

// jpegHeader is not valid UTF-8, so a text round trip would corrupt it.
var jpegHeader = []byte{0xff, 0xd8, 0xff, 0xe0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00, 0x01, 0xc3, 0x28}

func TestLDAPDepthIntegration(t *testing.T) {
	if os.Getenv("SHELLCN_LDAP_INTEGRATION") != "1" {
		t.Skip("set SHELLCN_LDAP_INTEGRATION=1 to run against OpenLDAP")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cfg := integrationConfig(ctx, t)
	open := func() *Session {
		sess, err := connect(ctx, plugin.ConnectConfig{Config: cfg, Net: plugintest.DirectTransport()})
		if err != nil {
			t.Fatalf("connect: %v", err)
		}
		t.Cleanup(func() { _ = sess.Close() })
		return sess.(*Session)
	}
	s := open()
	ou := "ou=depth," + itBaseDN
	mustAddEntry(ctx, t, s, itBaseDN, addEntryBody{RDN: "ou=depth", ObjectClass: "top,organizationalUnit"})

	t.Run("tree pages a big OU in natural order", func(t *testing.T) {
		big := "ou=big," + ou
		mustAddEntry(ctx, t, s, ou, addEntryBody{RDN: "ou=big", ObjectClass: "top,organizationalUnit"})
		for i := 1; i <= 250; i++ {
			mustAddEntry(ctx, t, s, big, addEntryBody{RDN: fmt.Sprintf("cn=user%d", i), ObjectClass: "top,person", Attributes: map[string][]string{"sn": {"x"}}})
		}
		var seen []string
		cursor := ""
		for pages := 0; ; pages++ {
			q := url.Values{"limit": {"100"}}
			if cursor != "" {
				q.Set("cursor", cursor)
			}
			res, err := treeChildren(rc(ctx, s, map[string]string{"dn": big}, q, nil))
			if err != nil {
				t.Fatal(err)
			}
			page := res.(plugin.Page[plugin.TreeNode])
			for _, n := range page.Items {
				seen = append(seen, n.Label)
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
		}
		if len(seen) != 250 {
			t.Fatalf("tree listed %d children, want all 250 (the size limit is %d)", len(seen), s.opts.SizeLimit)
		}
		if seen[0] != "cn=user1" || seen[1] != "cn=user2" || seen[9] != "cn=user10" {
			t.Fatalf("children not in natural order: %v", seen[:12])
		}
	})

	t.Run("concurrent tree loads share one connection", func(t *testing.T) {
		big := "ou=big," + ou
		errs := make(chan error, 6)
		for range 6 {
			go func() {
				_, err := treeChildren(rc(ctx, s, map[string]string{"dn": big}, url.Values{"limit": {"200"}}, nil))
				errs <- err
			}()
		}
		for range 6 {
			if err := <-errs; err != nil {
				t.Fatalf("a concurrent paged search failed: %v", err)
			}
		}
	})

	t.Run("a cancelled load gives up its turn and the next one runs", func(t *testing.T) {
		big := "ou=big," + ou
		release, err := s.acquirePaged(ctx)
		if err != nil {
			t.Fatal(err)
		}
		waiting, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() {
			_, err := treeChildren(rc(waiting, s, map[string]string{"dn": big}, nil, nil))
			done <- err
		}()
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("cancelled load = %v, want context.Canceled", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("a cancelled load stayed blocked behind the paged search")
		}
		release()
		res, err := treeChildren(rc(ctx, s, map[string]string{"dn": big}, url.Values{"limit": {"200"}}, nil))
		if err != nil || len(res.(plugin.Page[plugin.TreeNode]).Items) != 200 {
			t.Fatalf("the next load after a cancelled one = %v", err)
		}
	})

	t.Run("a deleted branch has no children rather than an error", func(t *testing.T) {
		res, err := treeChildren(rc(ctx, s, map[string]string{"dn": "ou=gone," + ou}, nil, nil))
		if err != nil || len(res.(plugin.Page[plugin.TreeNode]).Items) != 0 {
			t.Fatalf("children of a missing branch = %v, %v", res, err)
		}
	})

	person := "uid=ana," + ou
	mustAddEntry(ctx, t, s, ou, addEntryBody{RDN: "uid=ana", ObjectClass: "top,person,organizationalPerson,inetOrgPerson", Attributes: map[string][]string{
		"cn": {"Ana"}, "sn": {"A"}, "mail": {"a@example.org", "ana@example.org"},
	}})
	photo := ldapv3.NewModifyRequest(person, nil)
	photo.Add("jpegPhoto", []string{string(jpegHeader)})
	if err := s.conn.Modify(photo); err != nil {
		t.Fatal(err)
	}

	t.Run("attributes are one row per value with schema facts", func(t *testing.T) {
		res, err := entryAttributes(rc(ctx, s, map[string]string{"dn": person}, url.Values{"limit": {"500"}}, nil))
		if err != nil {
			t.Fatal(err)
		}
		rows := res.(plugin.Page[plugin.TableRow]).Items
		var mails int
		for _, r := range rows {
			switch r["attribute"] {
			case "mail":
				mails++
			case "jpegPhoto":
				if r["binary"] != true || !strings.HasPrefix(asString(r["value"]), "binary · ") {
					t.Fatalf("jpegPhoto row = %#v, want a binary placeholder", r)
				}
			case "sn":
				if r["required"] != true {
					t.Fatalf("sn is MUST for person: %#v", r)
				}
			case "cn":
				if r["syntax"] != "Directory String" {
					t.Fatalf("cn syntax = %v", r["syntax"])
				}
			}
		}
		if mails != 2 {
			t.Fatalf("mail rows = %d, want one per value", mails)
		}
		if rows[0]["attribute"] != "objectClass" {
			t.Fatalf("objectClass rows come first, got %v", rows[0]["attribute"])
		}
	})

	t.Run("editing one value leaves the others and the photo intact", func(t *testing.T) {
		mutate(ctx, t, s, person, updateAttribute, attrMutation{Key: valueKeyOf("mail", "a@example.org"), Values: map[string]any{"value": "first@example.org"}})
		entry, err := lookupEntry(s, person)
		if err != nil {
			t.Fatal(err)
		}
		mails := entry.GetAttributeValues("mail")
		sort.Strings(mails)
		if strings.Join(mails, ",") != "ana@example.org,first@example.org" {
			t.Fatalf("mail values = %v", mails)
		}
		if !bytes.Equal(entry.GetRawAttributeValue("jpegPhoto"), jpegHeader) {
			t.Fatal("jpegPhoto changed")
		}
		raw, _ := json.Marshal(attrMutation{Key: map[string]any{"attribute": "jpegPhoto", "raw": "/9j/"}, Values: map[string]any{"value": "x"}})
		if _, err := updateAttribute(rc(ctx, s, map[string]string{"dn": person}, nil, raw)); err == nil || !strings.Contains(plugin.UserMessage(err), "binary") {
			t.Fatalf("editing a binary value = %v, want a refusal", err)
		}
	})

	t.Run("LDIF export keeps binary values and imports back", func(t *testing.T) {
		res, err := ldifDownload(rc(ctx, s, map[string]string{"dn": person, "scope": scopeEntry}, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.(plugin.Download).Body)
		if !bytes.Contains(body, []byte("jpegPhoto:: ")) {
			t.Fatalf("binary value is not base64 in the export:\n%s", body)
		}
		if _, err := deleteEntry(rc(ctx, s, map[string]string{"dn": person}, nil, nil)); err != nil {
			t.Fatal(err)
		}
		in, _ := json.Marshal(map[string]any{"ldif": string(body)})
		out, err := ldifImport(rc(ctx, s, nil, nil, in))
		if err != nil {
			t.Fatal(err)
		}
		if r := out.(importResult); len(r.Done) != 1 || r.Failed != nil || !r.OK {
			t.Fatalf("import = %+v", r)
		}
		entry, err := lookupEntry(s, person)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(entry.GetRawAttributeValue("jpegPhoto"), jpegHeader) {
			t.Fatal("jpegPhoto did not survive export and import")
		}
	})

	t.Run("LDIF change records apply in order and stop at a failure", func(t *testing.T) {
		ldif := "dn: " + person + "\nchangetype: modify\nreplace: title\ntitle: Engineer\n-\n\n" +
			"dn: cn=missing," + ou + "\nchangetype: delete\n\n" +
			"dn: " + person + "\nchangetype: modify\nreplace: title\ntitle: Never\n-\n"
		in, _ := json.Marshal(map[string]any{"ldif": ldif})
		out, err := ldifImport(rc(ctx, s, nil, nil, in))
		if err != nil {
			t.Fatal(err)
		}
		r := out.(importResult)
		if len(r.Done) != 1 || r.Failed == nil || r.Failed.DN != "cn=missing,"+ou || r.NotTried != 1 || r.OK {
			t.Fatalf("import = %+v", r)
		}
		if len(r.Skipped) != 2 || r.Skipped[1].Reason != notTriedReason || r.Skipped[1].ID != person {
			t.Fatalf("skipped = %+v", r.Skipped)
		}
		entry, _ := lookupEntry(s, person)
		if got := entry.GetAttributeValue("title"); got != "Engineer" {
			t.Fatalf("title = %q; the record after the failure must not run", got)
		}
	})

	t.Run("an import with a record the user may not apply changes nothing", func(t *testing.T) {
		ldif := "dn: " + person + "\nchangetype: modify\nreplace: title\ntitle: Denied\n-\n\n" +
			"dn: " + person + "\nchangetype: delete\n"
		in, _ := json.Marshal(map[string]any{"ldif": ldif})
		denyDelete := rc(ctx, s, nil, nil, in).WithPermissionCheck(func(_ context.Context, perm string, _ plugin.RiskLevel) error {
			if perm == permEntriesDelete {
				return plugin.ErrForbidden
			}
			return nil
		})
		if _, err := ldifImport(denyDelete); !errors.Is(err, plugin.ErrForbidden) {
			t.Fatalf("import = %v, want forbidden", err)
		}
		entry, err := lookupEntry(s, person)
		if err != nil {
			t.Fatalf("the entry must still exist: %v", err)
		}
		if got := entry.GetAttributeValue("title"); got == "Denied" {
			t.Fatal("a record before the refused one was applied")
		}
	})

	t.Run("groups list, add and remove members, and entries show member of", func(t *testing.T) {
		group := "cn=ops," + ou
		mustAddEntry(ctx, t, s, ou, addEntryBody{RDN: "cn=ops", ObjectClass: "top,groupOfNames", Attributes: map[string][]string{"member": {"cn=placeholder"}}})
		body, _ := json.Marshal(map[string]any{"member": person})
		if _, err := addMember(rc(ctx, s, map[string]string{"dn": group}, nil, body)); err != nil {
			t.Fatal(err)
		}
		res, err := groupMembers(rc(ctx, s, map[string]string{"dn": group}, nil, nil))
		if !hasMember(res, err, person) {
			t.Fatalf("members after add = %#v, %v", res, err)
		}
		res, err = memberOf(rc(ctx, s, map[string]string{"dn": person}, nil, nil))
		if !hasDN(t, res, err, group) {
			t.Fatal("member of does not list the group")
		}
		if _, err := removeMember(rc(ctx, s, map[string]string{"dn": group, "member": person, "attribute": "member"}, nil, nil)); err != nil {
			t.Fatal(err)
		}
		res, err = groupMembers(rc(ctx, s, map[string]string{"dn": group}, nil, nil))
		if hasMember(res, err, person) {
			t.Fatal("member still listed after remove")
		}
	})

	t.Run("set password lets the user bind with it", func(t *testing.T) {
		probe := open()
		for _, hashing := range []string{hashServer, hashSSHA} {
			pw := "pw-" + hashing + "-Secret1"
			body, _ := json.Marshal(map[string]any{"password": pw, "hashing": hashing})
			if _, err := setPassword(rc(ctx, s, map[string]string{"dn": person}, nil, body)); err != nil {
				t.Fatalf("%s: %v", hashing, err)
			}
			if err := probe.conn.Bind(person, pw); err != nil {
				t.Fatalf("%s: bind with the new password: %v", hashing, err)
			}
			entry, _ := lookupEntry(s, person)
			stored := entry.GetAttributeValue("userPassword")
			if stored == pw || (hashing == hashSSHA && !strings.HasPrefix(stored, "{SSHA}")) {
				t.Fatalf("%s: stored userPassword = %q", hashing, stored)
			}
		}
	})

	t.Run("add object class asks for the attributes it requires", func(t *testing.T) {
		body, _ := json.Marshal(map[string]any{"object_class": "posixAccount"})
		_, err := addObjectClass(rc(ctx, s, map[string]string{"dn": person}, nil, body))
		fields := plugin.FieldErrorsFrom(err)
		if len(fields) != 1 || !strings.Contains(fields[0].Message, "uidNumber") || !strings.Contains(fields[0].Message, "homeDirectory") {
			t.Fatalf("missing MUST attributes = %v", err)
		}
		body, _ = json.Marshal(map[string]any{"object_class": "posixAccount", "attributes": map[string]any{
			"uidNumber": []string{"1500"}, "gidNumber": []string{"1500"}, "homeDirectory": []string{"/home/ana"},
		}})
		if _, err := addObjectClass(rc(ctx, s, map[string]string{"dn": person}, nil, body)); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a bad filter says why", func(t *testing.T) {
		_, err := searchEntries(rc(ctx, s, nil, url.Values{"filter": {"(uid=ana"}}, nil))
		if msg := plugin.UserMessage(err); !strings.HasPrefix(msg, "The LDAP filter is not valid: ") || len(msg) < 35 {
			t.Fatalf("filter error = %q", msg)
		}
	})

	t.Run("delete explains children, and subtree delete removes them", func(t *testing.T) {
		_, err := deleteEntry(rc(ctx, s, map[string]string{"dn": ou}, nil, nil))
		if !strings.Contains(plugin.UserMessage(err), "Delete subtree") {
			t.Fatalf("non-leaf delete = %v", err)
		}
		if _, err := deleteSubtree(rc(ctx, s, map[string]string{"dn": itBaseDN}, nil, nil)); err == nil {
			t.Fatal("the base DN must not be subtree-deleted")
		}
		res, err := deleteSubtree(rc(ctx, s, map[string]string{"dn": ou}, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		if r := res.(subtreeResult); r.Deleted < 254 {
			t.Fatalf("deleted %d entries", r.Deleted)
		}
		if _, err := lookupEntry(s, ou); err == nil {
			t.Fatal("the subtree root still exists")
		}
	})

	t.Run("server info reports the session and the directory", func(t *testing.T) {
		res, err := serverInfo(rc(ctx, s, nil, nil, nil))
		if err != nil {
			t.Fatal(err)
		}
		row := res.(plugin.TableRow)
		if !strings.Contains(asString(row["extensions"]), "Password Modify") || !strings.Contains(asString(row["encryption"]), "plaintext") {
			t.Fatalf("server info = %#v", row)
		}
	})
}

func hasMember(res any, err error, dn string) bool {
	if err != nil {
		return false
	}
	for _, r := range res.(plugin.Page[plugin.TableRow]).Items {
		if strings.EqualFold(asString(r["member"]), dn) {
			return true
		}
	}
	return false
}
