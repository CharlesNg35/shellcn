package ldap

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	ldapv3 "github.com/go-ldap/ldap/v3"
)

const ldifLineWidth = 76

// safeString reports whether RFC 2849 lets v be written as a plain value:
// no NUL/CR/LF, no leading space, colon or less-than, no trailing space, and
// valid UTF-8 (the spec's SAFE-STRING is ASCII; UTF-8 is base64-encoded by
// strict tools, so it is here too).
func safeString(v string) bool {
	if v == "" {
		return true
	}
	if v[0] == ' ' || v[0] == ':' || v[0] == '<' || v[len(v)-1] == ' ' {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c == 0 || c == '\n' || c == '\r' || c >= 0x80 {
			return false
		}
	}
	return true
}

func writeLDIFLine(w io.Writer, name string, value []byte) {
	var line string
	if s := string(value); safeString(s) {
		line = name + ": " + s
	} else {
		line = name + ":: " + base64.StdEncoding.EncodeToString(value)
	}
	writeFolded(w, line)
}

// writeFolded wraps a line at the LDIF width; continuation lines start with
// one space.
func writeFolded(w io.Writer, line string) {
	for len(line) > ldifLineWidth {
		cut := ldifLineWidth
		for cut > 1 && !utf8.RuneStart(line[cut]) {
			cut--
		}
		_, _ = io.WriteString(w, line[:cut]+"\n ")
		line = line[cut:]
	}
	_, _ = io.WriteString(w, line+"\n")
}

// writeLDIFEntry writes one content record, objectClass first.
func writeLDIFEntry(w io.Writer, entry *ldapv3.Entry) {
	writeLDIFLine(w, "dn", []byte(entry.DN))
	for _, attr := range orderedAttributes(entry) {
		// Password hashes are not copied out wherever the ACL lets them be read.
		if passwordAttributes[strings.ToLower(attr.Name)] {
			continue
		}
		for _, v := range attr.ByteValues {
			writeLDIFLine(w, attr.Name, v)
		}
	}
	_, _ = io.WriteString(w, "\n")
}

func orderedAttributes(entry *ldapv3.Entry) []*ldapv3.EntryAttribute {
	out := make([]*ldapv3.EntryAttribute, 0, len(entry.Attributes))
	for _, a := range entry.Attributes {
		if strings.EqualFold(a.Name, "objectClass") {
			out = append([]*ldapv3.EntryAttribute{a}, out...)
			continue
		}
		out = append(out, a)
	}
	return out
}

func entriesLDIF(entries []*ldapv3.Entry) []byte {
	var b bytes.Buffer
	b.WriteString("version: 1\n\n")
	for _, e := range entries {
		writeLDIFEntry(&b, e)
	}
	return b.Bytes()
}

// ldifRecord is one parsed LDIF record: a content record (changetype add) or
// a change record.
type ldifRecord struct {
	Line        int
	DN          string
	ChangeType  string
	Attrs       []ldifAttr
	Mods        []ldifMod
	NewRDN      string
	DeleteOld   bool
	NewSuperior string
}

type ldifAttr struct {
	Name  string
	Value []byte
}

type ldifMod struct {
	Op     string
	Name   string
	Values [][]byte
}

const maxLDIFRecords = 10000

// parseLDIF reads RFC 2849 content and change records. URL values (name:<)
// are refused: the gateway must not read files or fetch URLs on a user's
// behalf.
func parseLDIF(r io.Reader) ([]ldifRecord, error) {
	lines, err := unfoldLDIF(r)
	if err != nil {
		return nil, err
	}
	var records []ldifRecord
	var block []ldifLine
	flush := func() error {
		if len(block) == 0 {
			return nil
		}
		rec, err := parseLDIFRecord(block)
		block = nil
		if err != nil {
			return err
		}
		if rec != nil {
			records = append(records, *rec)
			if len(records) > maxLDIFRecords {
				return fmt.Errorf("more than %d records; split the file", maxLDIFRecords)
			}
		}
		return nil
	}
	for _, l := range lines {
		if l.text == "" {
			if err := flush(); err != nil {
				return nil, err
			}
			continue
		}
		block = append(block, l)
	}
	if err := flush(); err != nil {
		return nil, err
	}
	return records, nil
}

type ldifLine struct {
	no   int
	text string
}

func unfoldLDIF(r io.Reader) ([]ldifLine, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	var out []ldifLine
	no := 0
	for sc.Scan() {
		no++
		text := strings.TrimSuffix(sc.Text(), "\r")
		if no == 1 {
			text = strings.TrimPrefix(text, "\ufeff")
		}
		if strings.HasPrefix(text, "#") {
			continue
		}
		if strings.HasPrefix(text, " ") && len(out) > 0 && out[len(out)-1].text != "" {
			out[len(out)-1].text += text[1:]
			continue
		}
		out = append(out, ldifLine{no: no, text: text})
	}
	return out, sc.Err()
}

func splitLDIFLine(l ldifLine) (string, []byte, error) {
	name, rest, ok := strings.Cut(l.text, ":")
	if !ok || strings.TrimSpace(name) == "" {
		return "", nil, fmt.Errorf("line %d: expected \"attribute: value\"", l.no)
	}
	name = strings.TrimSpace(name)
	switch {
	case strings.HasPrefix(rest, ":"):
		v, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rest[1:]))
		if err != nil {
			return "", nil, fmt.Errorf("line %d: %s is not valid base64", l.no, name)
		}
		return name, v, nil
	case strings.HasPrefix(rest, "<"):
		return "", nil, fmt.Errorf("line %d: URL values (%s:<) are not supported; inline the value or base64-encode it", l.no, name)
	default:
		return name, []byte(strings.TrimLeft(rest, " ")), nil
	}
}

func parseLDIFRecord(block []ldifLine) (*ldifRecord, error) {
	first := 0
	if name, v, err := splitLDIFLine(block[0]); err == nil && strings.EqualFold(name, "version") {
		if string(v) != "1" {
			return nil, fmt.Errorf("line %d: only LDIF version 1 is supported", block[0].no)
		}
		first = 1
		if len(block) == 1 {
			return nil, nil
		}
	}
	name, v, err := splitLDIFLine(block[first])
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(name, "dn") {
		return nil, fmt.Errorf("line %d: a record must start with a dn line", block[first].no)
	}
	rec := &ldifRecord{Line: block[first].no, DN: string(v), ChangeType: "add"}
	if _, err := ldapv3.ParseDN(rec.DN); err != nil {
		return nil, fmt.Errorf("line %d: %q is not a valid DN", block[first].no, rec.DN)
	}
	rest := block[first+1:]
	if len(rest) > 0 {
		if n, _, err := splitLDIFLine(rest[0]); err != nil {
			return nil, err
		} else if strings.EqualFold(n, "control") {
			return nil, fmt.Errorf("line %d: LDIF controls are not supported", rest[0].no)
		}
	}
	if len(rest) > 0 {
		if n, v, _ := splitLDIFLine(rest[0]); strings.EqualFold(n, "changetype") {
			rec.ChangeType = strings.ToLower(strings.TrimSpace(string(v)))
			rest = rest[1:]
		}
	}
	switch rec.ChangeType {
	case "add":
		for _, l := range rest {
			n, v, err := splitLDIFLine(l)
			if err != nil {
				return nil, err
			}
			rec.Attrs = append(rec.Attrs, ldifAttr{Name: n, Value: v})
		}
		if len(rec.Attrs) == 0 {
			return nil, fmt.Errorf("line %d: %s has no attributes to add", rec.Line, rec.DN)
		}
	case "delete":
		if len(rest) > 0 {
			return nil, fmt.Errorf("line %d: a delete record has no attributes", rest[0].no)
		}
	case "modrdn", "moddn":
		for _, l := range rest {
			n, v, err := splitLDIFLine(l)
			if err != nil {
				return nil, err
			}
			switch strings.ToLower(n) {
			case "newrdn":
				rec.NewRDN = string(v)
			case "deleteoldrdn":
				rec.DeleteOld = string(v) == "1"
			case "newsuperior":
				rec.NewSuperior = string(v)
			default:
				return nil, fmt.Errorf("line %d: unexpected %s in a modrdn record", l.no, n)
			}
		}
		if rec.NewRDN == "" {
			return nil, fmt.Errorf("line %d: a modrdn record needs newrdn", rec.Line)
		}
	case "modify":
		mods, err := parseLDIFMods(rest)
		if err != nil {
			return nil, err
		}
		rec.Mods = mods
	default:
		return nil, fmt.Errorf("line %d: unknown changetype %q", rec.Line, rec.ChangeType)
	}
	return rec, nil
}

func parseLDIFMods(lines []ldifLine) ([]ldifMod, error) {
	var mods []ldifMod
	var cur *ldifMod
	for _, l := range lines {
		if l.text == "-" {
			if cur == nil {
				return nil, fmt.Errorf("line %d: unexpected -", l.no)
			}
			mods = append(mods, *cur)
			cur = nil
			continue
		}
		n, v, err := splitLDIFLine(l)
		if err != nil {
			return nil, err
		}
		if cur == nil {
			op := strings.ToLower(n)
			if op != "add" && op != "delete" && op != "replace" {
				return nil, fmt.Errorf("line %d: expected an add, delete or replace line, got %q", l.no, n)
			}
			cur = &ldifMod{Op: op, Name: strings.TrimSpace(string(v))}
			continue
		}
		if !strings.EqualFold(n, cur.Name) {
			return nil, fmt.Errorf("line %d: %s inside the %s: %s block", l.no, n, cur.Op, cur.Name)
		}
		cur.Values = append(cur.Values, v)
	}
	if cur != nil {
		mods = append(mods, *cur)
	}
	if len(mods) == 0 {
		return nil, fmt.Errorf("a modify record has no changes")
	}
	return mods, nil
}
