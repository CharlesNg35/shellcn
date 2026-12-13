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
	entries, err := searchLimit(rc.Ctx, s, dn, scope, "(objectClass=*)", []string{"*"}, browseCap)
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
	if len(text) > maxImportBytes {
		return nil, fieldError("ldif", "The pasted LDIF is larger than 32 MiB; split it.")
	}
	return []byte(text), nil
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
