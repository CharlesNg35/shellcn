package ldap

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestLDIFWritesUnsafeValuesAsBase64AndFoldsLongLines(t *testing.T) {
	var b bytes.Buffer
	writeLDIFEntry(&b, &ldapv3.Entry{DN: "cn=Zoë,dc=example,dc=org", Attributes: []*ldapv3.EntryAttribute{
		{Name: "cn", ByteValues: [][]byte{[]byte("Zoë")}},
		{Name: "objectClass", ByteValues: [][]byte{[]byte("person")}},
		{Name: "description", ByteValues: [][]byte{[]byte(" leading space"), []byte("line\nbreak"), []byte(strings.Repeat("x", 100))}},
		{Name: "jpegPhoto", ByteValues: [][]byte{{0xff, 0xd8, 0x00}}},
	}})
	out := b.String()
	for _, want := range []string{
		"dn:: " + base64.StdEncoding.EncodeToString([]byte("cn=Zoë,dc=example,dc=org")),
		"objectClass: person\ncn:: ",
		"description:: " + base64.StdEncoding.EncodeToString([]byte(" leading space")),
		"description:: " + base64.StdEncoding.EncodeToString([]byte("line\nbreak")),
		"jpegPhoto:: /9gA",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("LDIF missing %q:\n%s", want, out)
		}
	}
	for _, line := range strings.Split(out, "\n") {
		if len(line) > ldifLineWidth+1 {
			t.Fatalf("line longer than %d: %q", ldifLineWidth, line)
		}
	}
	recs, err := parseLDIF(strings.NewReader(out))
	if err != nil || len(recs) != 1 {
		t.Fatalf("round trip: %v %+v", err, recs)
	}
	var long []byte
	for _, a := range recs[0].Attrs {
		if a.Name == "description" && len(a.Value) == 100 {
			long = a.Value
		}
	}
	if string(long) != strings.Repeat("x", 100) {
		t.Fatalf("folded value did not unfold: %q", long)
	}
}

func TestLDIFParsesChangeRecords(t *testing.T) {
	in := "version: 1\n\n# comment\ndn: uid=a,dc=x\nchangetype: modify\nadd: mail\nmail: a@x\nmail: b@x\n-\ndelete: title\n-\nreplace: cn\ncn: A\n-\n\n" +
		"dn: uid=b,dc=x\nchangetype: modrdn\nnewrdn: uid=c\ndeleteoldrdn: 1\nnewsuperior: ou=y,dc=x\n\n" +
		"dn: uid=d,dc=x\nchangetype: delete\n"
	recs, err := parseLDIF(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 {
		t.Fatalf("records = %d", len(recs))
	}
	m := recs[0].Mods
	if len(m) != 3 || m[0].Op != "add" || len(m[0].Values) != 2 || m[1].Op != "delete" || len(m[1].Values) != 0 || m[2].Op != "replace" {
		t.Fatalf("mods = %+v", m)
	}
	if r := recs[1]; r.ChangeType != "modrdn" || r.NewRDN != "uid=c" || !r.DeleteOld || r.NewSuperior != "ou=y,dc=x" {
		t.Fatalf("modrdn = %+v", r)
	}
	if recs[2].ChangeType != "delete" {
		t.Fatalf("delete = %+v", recs[2])
	}
}

func TestLDIFRefusesURLValuesAndBadRecords(t *testing.T) {
	for name, in := range map[string]string{
		"url":        "dn: cn=a,dc=x\njpegPhoto:< file:///etc/passwd\n",
		"no dn":      "cn: a\n",
		"bad base64": "dn: cn=a,dc=x\ncn:: !!!\n",
		"bad op":     "dn: cn=a,dc=x\nchangetype: modify\nerase: cn\n-\n",
		"bad dn":     "dn: not a dn\ncn: a\n",
	} {
		if _, err := parseLDIF(strings.NewReader(in)); err == nil {
			t.Errorf("%s: parsed without error", name)
		}
	}
	_, err := parseLDIF(strings.NewReader("dn: cn=a,dc=x\ncn: a\n\ndn: cn=b,dc=x\njpegPhoto:< file:///etc/shadow\n"))
	if err == nil || !strings.Contains(err.Error(), "line 5:") {
		t.Fatalf("error should name the line: %v", err)
	}
}

const (
	cnDef     = "( 2.5.4.3 NAME ( 'cn' 'commonName' ) DESC 'RFC4519: common name' SUP name )"
	nameDef   = "( 2.5.4.41 NAME 'name' EQUALITY caseIgnoreMatch SYNTAX 1.3.6.1.4.1.1466.115.121.1.15{32768} )"
	uidNumDef = "( 1.3.6.1.1.1.1.0 NAME 'uidNumber' EQUALITY integerMatch SYNTAX 1.3.6.1.4.1.1466.115.121.1.27 SINGLE-VALUE )"
	photoDef  = "( 0.9.2342.19200300.100.1.60 NAME 'jpegPhoto' SYNTAX 1.3.6.1.4.1.1466.115.121.1.28 )"
	topDef    = "( 2.5.6.0 NAME 'top' ABSTRACT MUST objectClass )"
	personDef = "( 2.5.6.6 NAME 'person' SUP top STRUCTURAL MUST ( sn $ cn ) MAY ( userPassword $ description ) )"
	posixDef  = "( 1.3.6.1.1.1.2.0 NAME 'posixAccount' DESC 'Abstraction of an account' SUP top AUXILIARY MUST ( cn $ uid $ uidNumber $ gidNumber $ homeDirectory ) MAY ( gecos ) )"
)

func TestSchemaReadsSyntaxSingleValueAndRequired(t *testing.T) {
	d := parseSchema([]string{cnDef, nameDef, uidNumDef, photoDef}, []string{topDef, personDef, posixDef})
	if got := d.syntaxLabel("commonName"); got != "Directory String" {
		t.Fatalf("cn syntax via SUP name = %q", got)
	}
	if !d.singleValued("uidnumber") || d.singleValued("cn") {
		t.Fatal("SINGLE-VALUE not read")
	}
	if !d.isBinary("jpegPhoto") || d.isBinary("cn") || !d.isBinary("userCertificate;binary") || !d.isBinary("objectGUID") {
		t.Fatal("binary detection wrong")
	}
	req := d.required([]string{"person"})
	if !req["sn"] || !req["cn"] || !req["commonname"] || !req["objectclass"] || req["description"] {
		t.Fatalf("required = %v", req)
	}
	entry := &ldapv3.Entry{Attributes: []*ldapv3.EntryAttribute{{Name: "cn"}, {Name: "uid"}}}
	got := missingRequired(d, entry, "posixAccount", map[string]bool{"gidnumber": true})
	if strings.Join(got, ",") != "homeDirectory,uidNumber" {
		t.Fatalf("missing = %v", got)
	}
	if c := d.classes["posixaccount"]; c == nil || c.Kind != "auxiliary" {
		t.Fatalf("class kind = %+v", c)
	}
}

func TestAttributeRowsKeepBinaryValuesOutOfTheGrid(t *testing.T) {
	d := parseSchema([]string{photoDef}, []string{topDef, personDef})
	rows := attributeRows(d, &ldapv3.Entry{DN: "cn=a,dc=x", Attributes: []*ldapv3.EntryAttribute{
		{Name: "mail", Values: []string{"a@x", "b@x"}, ByteValues: [][]byte{[]byte("a@x"), []byte("b@x")}},
		{Name: "jpegPhoto", ByteValues: [][]byte{bytes.Repeat([]byte{0xff}, 2048)}},
		{Name: "objectClass", ByteValues: [][]byte{[]byte("top"), []byte("person")}},
		{Name: "secret", ByteValues: [][]byte{{0x00, 0x01}}},
		{Name: "hasSubordinates", ByteValues: [][]byte{[]byte("FALSE")}},
	}})
	if len(rows) != 6 || rows[0]["attribute"] != "objectClass" { // hasSubordinates is the server's, not editable
		t.Fatalf("rows = %v", rows)
	}
	for _, r := range rows {
		switch r["attribute"] {
		case "jpegPhoto":
			if r["value"] != "binary · 2.0 KiB" || r["binary"] != true {
				t.Fatalf("photo row = %v", r)
			}
		case "secret":
			if r["binary"] != true {
				t.Fatalf("a non-UTF-8 value with no schema must still be treated as binary: %v", r)
			}
		}
		raw, _ := base64.StdEncoding.DecodeString(r["raw"].(string))
		if len(raw) == 0 {
			t.Fatalf("row key lost the original bytes: %v", r)
		}
	}
}

func TestSaltedHashesVerify(t *testing.T) {
	salt := []byte("0123456789abcdef")
	got, err := sshaHash(hashSSHA512, "s3cret", salt)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(got, "{SSHA512}"))
	sum := sha512.Sum512(append([]byte("s3cret"), salt...))
	if !strings.HasPrefix(got, "{SSHA512}") || !bytes.Equal(raw[:64], sum[:]) || !bytes.Equal(raw[64:], salt) {
		t.Fatalf("SSHA512 = %s", got)
	}
	if _, err := sshaHash("md5", "x", salt); err == nil {
		t.Fatal("unknown scheme accepted")
	}
	if got := adPassword("Ab1"); !bytes.Equal(got, []byte{'"', 0, 'A', 0, 'b', 0, '1', 0, '"', 0}) {
		t.Fatalf("unicodePwd = %v", got)
	}
}

func TestFilterErrorsCarryTheParserReason(t *testing.T) {
	_, err := searchFilter("(uid=jdoe")
	msg := plugin.UserMessage(err)
	if !strings.HasPrefix(msg, "The LDAP filter is not valid: ") || strings.Contains(msg, "Result Code") {
		t.Fatalf("filter error = %q", msg)
	}
}

func TestDepthRoutesCarryPermissionRiskAndConfirm(t *testing.T) {
	byID := map[string]plugin.Route{}
	for _, r := range routes() {
		byID[r.ID] = r
	}
	sub := byID["ldap.entry.delete_subtree"]
	if !sub.Critical || sub.Risk != plugin.RiskDestructive || sub.Permission != "ldap.entries.delete" {
		t.Fatalf("subtree delete must be critical (typed confirm): %+v", sub)
	}
	if pw := byID["ldap.entry.password"]; pw.Permission != "ldap.entries.password" || pw.Input == nil || pw.Input.Groups[0].Fields[0].Type != plugin.FieldPassword {
		t.Fatalf("password route = %+v", pw)
	}
	if imp := byID["ldap.ldif.import"]; imp.Risk != plugin.RiskDestructive || !imp.Critical {
		t.Fatalf("LDIF import can delete, so it is destructive and critical (typed confirm): %+v", imp)
	}
	rename := entryRenameSchema().Groups[0].Fields[0]
	if rename.Key != "new_rdn" || rename.Default != "${resource.name}" {
		t.Fatalf("rename starts from the current RDN: %+v", rename)
	}
	m := New().Manifest()
	tabs := map[string]plugin.Panel{}
	for _, p := range m.Resources[0].Detail.Tabs {
		tabs[p.Key] = p
	}
	for key, want := range map[string]map[string]any{
		"members":   {"entryType": "group"},
		"member_of": {"entryType": "person"},
		"server":    {"isBase": true},
	} {
		tab, ok := tabs[key]
		if !ok || tab.VisibleWhen == nil || !tab.VisibleWhen.Matches(want) || tab.VisibleWhen.Matches(map[string]any{"entryType": "container"}) {
			t.Fatalf("tab %s visibility = %+v", key, tab.VisibleWhen)
		}
	}
}

func TestRowsMarkTheBaseEntry(t *testing.T) {
	base := &ldapv3.Entry{DN: "dc=Example,dc=com"}
	if entryRow(base, false, "dc=example,dc=com")["isBase"] != true {
		t.Fatal("the base entry row must say so, or the Server tab never shows from a list")
	}
	if entryRow(&ldapv3.Entry{DN: "ou=x,dc=example,dc=com"}, false, "dc=example,dc=com")["isBase"] != false {
		t.Fatal("a child is not the base")
	}
}

func importRC(denied ...string) (*plugin.RequestContext, *[]string) {
	var asked []string
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil).
		WithPermissionCheck(func(_ context.Context, perm string, risk plugin.RiskLevel) error {
			key := perm + "/" + string(risk)
			asked = append(asked, key)
			for _, d := range denied {
				if d == key {
					return errors.New("denied")
				}
			}
			return nil
		})
	return rc, &asked
}

func mustParseLDIF(t *testing.T, text string) []ldifRecord {
	t.Helper()
	recs, err := parseLDIF(strings.NewReader(text))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func TestImportPlanChecksEveryPermissionTheRecordsNeed(t *testing.T) {
	recs := mustParseLDIF(t, "dn: cn=a,dc=x\nchangetype: modify\nreplace: mail\nmail: a@x\n-\n\n"+
		"dn: cn=b,dc=x\nchangetype: modrdn\nnewrdn: cn=c\ndeleteoldrdn: 1\n\n"+
		"dn: cn=d,dc=x\nchangetype: modify\nreplace: userPassword\nuserPassword: s3cret\n-\ndelete: description\n-\n\n"+
		"dn: cn=e,dc=x\nchangetype: delete\n")
	rc, asked := importRC()
	if err := planImport(rc, recs); err != nil {
		t.Fatal(err)
	}
	want := "ldap.entries.write/write,ldap.entries.write/destructive,ldap.entries.password/write,ldap.entries.delete/destructive"
	if got := strings.Join(*asked, ","); got != want {
		t.Fatalf("asked %s, want %s", got, want)
	}
}

func TestImportPlanRefusesBeforeApplyingAnything(t *testing.T) {
	for name, tc := range map[string]struct {
		ldif, denied, want string
		forbidden          bool
	}{
		"delete without the delete permission":     {"dn: cn=a,dc=x\ncn: a\nobjectClass: person\nsn: a\n\ndn: cn=b,dc=x\nchangetype: delete\n", "ldap.entries.delete/destructive", "Line 6 (cn=b,dc=x): deleting entries needs the ldap.entries.delete permission", true},
		"password without the password permission": {"dn: cn=a,dc=x\nobjectClass: person\nuserPassword: x\n", "ldap.entries.password/write", "setting passwords needs the ldap.entries.password permission", true},
		"rename to a bad RDN":                      {"dn: cn=a,dc=x\nchangetype: modrdn\nnewrdn: not an rdn\ndeleteoldrdn: 1\n", "", "Line 1: the new RDN", false},
		"move under a bad superior":                {ldif: "dn: cn=a,dc=x\nchangetype: moddn\nnewrdn: cn=a\ndeleteoldrdn: 0\nnewsuperior: bogus\n", want: "Line 1: the new superior \"bogus\" is not valid"},
	} {
		t.Run(name, func(t *testing.T) {
			rc, _ := importRC(tc.denied)
			err := planImport(rc, mustParseLDIF(t, tc.ldif))
			if err == nil || !strings.Contains(plugin.UserMessage(err), tc.want) || !strings.Contains(plugin.UserMessage(err), "Nothing was changed") {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if errors.Is(err, plugin.ErrForbidden) != tc.forbidden {
				t.Fatalf("forbidden = %v, want %v", errors.Is(err, plugin.ErrForbidden), tc.forbidden)
			}
		})
	}
}

func TestImportPlanFailsClosedWithoutThePolicy(t *testing.T) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	if err := planImport(rc, mustParseLDIF(t, "dn: cn=a,dc=x\nchangetype: delete\n")); !errors.Is(err, plugin.ErrForbidden) {
		t.Fatalf("no policy attached = %v, want forbidden", err)
	}
}

func TestImportSummaryNamesTheFailureAndWhatWasNotTried(t *testing.T) {
	r := importResult{PreviewOutcome: plugin.PreviewOutcome{Done: []string{"cn=a"}}, Failed: &importFailure{Line: 4, DN: "cn=b", Reason: "No such object."}, NotTried: 2}
	if got := importSummary(r); got != "1 record applied. Line 4 (cn=b) failed: No such object.; the 2 records after it were not applied." {
		t.Fatalf("summary = %q", got)
	}
}

func TestSessionPagedTurnHonoursCancellation(t *testing.T) {
	s := &Session{paged: make(chan struct{}, 1)}
	release, err := s.acquirePaged(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.acquirePaged(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("waiting with a cancelled context = %v", err)
	}
	release()
	again, err := s.acquirePaged(context.Background())
	if err != nil {
		t.Fatalf("the turn was not released: %v", err)
	}
	again()
}

func TestLDIFLeavesPasswordHashesOut(t *testing.T) {
	out := string(entriesLDIF([]*ldapv3.Entry{{DN: "cn=a,dc=x", Attributes: []*ldapv3.EntryAttribute{
		{Name: "cn", ByteValues: [][]byte{[]byte("a")}},
		{Name: "userPassword", ByteValues: [][]byte{[]byte("{SSHA}secret")}},
	}}}))
	if strings.Contains(out, "userPassword") || strings.Contains(out, "SSHA") || !strings.Contains(out, "cn: a") {
		t.Fatalf("export = %q", out)
	}
}

func TestPastedLDIFIsCapped(t *testing.T) {
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	if _, err := importSource(rc, strings.Repeat("x", maxImportBytes+1)); err == nil || !strings.Contains(plugin.UserMessage(err), "32 MiB") {
		t.Fatalf("oversized paste = %v", err)
	}
}
