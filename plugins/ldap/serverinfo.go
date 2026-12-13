package ldap

import (
	"crypto/tls"
	"crypto/x509"
	"strings"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

var rootDSEAttrs = []string{
	"vendorName", "vendorVersion", "supportedLDAPVersion", "namingContexts", "defaultNamingContext",
	"subschemaSubentry", "supportedControl", "supportedExtension", "supportedSASLMechanisms",
	"supportedFeatures", "supportedCapabilities", "forestFunctionality", "domainControllerFunctionality", "dnsHostName", "serverName",
}

// controlNames name the controls and extensions people look for.
var controlNames = map[string]string{
	"1.2.840.113556.1.4.319":    "Paged results",
	"1.2.840.113556.1.4.473":    "Server-side sort",
	"1.2.840.113556.1.4.805":    "Tree delete",
	"2.16.840.1.113730.3.4.9":   "Virtual list view",
	"1.3.6.1.1.12":              "Assertion",
	"1.3.6.1.4.1.4203.1.10.1":   "Subentries",
	"1.3.6.1.1.13.1":            "Pre-read",
	"1.3.6.1.1.13.2":            "Post-read",
	"1.3.6.1.4.1.4203.1.9.1.1":  "Content synchronization",
	"2.16.840.1.113730.3.4.2":   "Manage DSA IT",
	"1.3.6.1.4.1.42.2.27.8.5.1": "Password policy",
	"1.3.6.1.4.1.1466.20037":    "StartTLS",
	"1.3.6.1.4.1.4203.1.11.1":   "Password Modify",
	"1.3.6.1.4.1.4203.1.11.3":   "Who am I?",
	"1.3.6.1.1.8":               "Cancel",
	"1.2.840.113556.1.4.1781":   "Fast concurrent bind",
	"1.2.840.113556.1.4.1339":   "Domain scope",
	"1.2.840.113556.1.4.417":    "Show deleted",
	"1.2.840.113556.1.4.528":    "Notification",
	"1.2.840.113556.1.4.801":    "Security descriptor flags",
}

func namedOIDs(oids []string) string {
	out := make([]string, 0, len(oids))
	for _, oid := range oids {
		if n, ok := controlNames[oid]; ok {
			out = append(out, n)
		}
	}
	if len(out) == 0 && len(oids) > 0 {
		return strings.Join(oids, ", ")
	}
	return strings.Join(out, ", ")
}

func (s *Session) rootDSE() (*ldapv3.Entry, error) {
	res, err := s.conn.Search(ldapv3.NewSearchRequest("", ldapv3.ScopeBaseObject, ldapv3.NeverDerefAliases, 1, int(s.opts.Timeout.Seconds()), false, "(objectClass=*)", rootDSEAttrs, nil))
	if err != nil {
		return nil, ldapErr(err)
	}
	if len(res.Entries) == 0 {
		return &ldapv3.Entry{}, nil
	}
	return res.Entries[0], nil
}

func (s *Session) isActiveDirectory() bool {
	s.dseOnce.Do(func() {
		if dse, err := s.rootDSE(); err == nil {
			s.isAD = isActiveDirectoryDSE(dse)
		}
	})
	return s.isAD
}

// adCapability is LDAP_CAP_ACTIVE_DIRECTORY_OID.
const adCapability = "1.2.840.113556.1.4.800"

func isActiveDirectoryDSE(dse *ldapv3.Entry) bool {
	if dse.GetAttributeValue("forestFunctionality") != "" {
		return true
	}
	for _, c := range dse.GetAttributeValues("supportedCapabilities") {
		if c == adCapability {
			return true
		}
	}
	return false
}

func (s *Session) secure() bool {
	_, ok := s.conn.TLSConnectionState()
	return ok
}

func serverInfo(rc *plugin.RequestContext) (any, error) {
	s, err := ldapSession(rc)
	if err != nil {
		return nil, err
	}
	dse, err := s.rootDSE()
	if err != nil {
		return nil, err
	}
	out := plugin.TableRow{
		"host":           s.opts.Host,
		"port":           s.opts.Port,
		"baseDN":         s.opts.BaseDN,
		"bindDN":         s.opts.BindDN,
		"readOnly":       s.opts.ReadOnly,
		"vendor":         strings.TrimSpace(dse.GetAttributeValue("vendorName") + " " + dse.GetAttributeValue("vendorVersion")),
		"ldapVersions":   strings.Join(dse.GetAttributeValues("supportedLDAPVersion"), ", "),
		"namingContexts": strings.Join(dse.GetAttributeValues("namingContexts"), "\n"),
		"saslMechanisms": strings.Join(dse.GetAttributeValues("supportedSASLMechanisms"), ", "),
		"controls":       namedOIDs(dse.GetAttributeValues("supportedControl")),
		"extensions":     namedOIDs(dse.GetAttributeValues("supportedExtension")),
		"dnsHostName":    dse.GetAttributeValue("dnsHostName"),
		"encryption":     encryptionLabel(s.opts.Encryption),
	}
	if out["vendor"] == "" && s.isActiveDirectory() {
		out["vendor"] = "Microsoft Active Directory"
	}
	if state, ok := s.conn.TLSConnectionState(); ok {
		out["tlsVersion"] = tls.VersionName(state.Version)
		out["cipher"] = tls.CipherSuiteName(state.CipherSuite)
		if len(state.PeerCertificates) > 0 {
			addCertificate(out, state.PeerCertificates[0])
		}
		out["verified"] = len(state.VerifiedChains) > 0
	}
	return out, nil
}

func addCertificate(out plugin.TableRow, cert *x509.Certificate) {
	out["certSubject"] = cert.Subject.String()
	out["certIssuer"] = cert.Issuer.String()
	out["certNotAfter"] = cert.NotAfter.UTC().Format("2006-01-02T15:04:05Z")
	out["certNames"] = strings.Join(cert.DNSNames, ", ")
}

func encryptionLabel(enc string) string {
	switch enc {
	case encLDAPS:
		return "LDAPS (TLS from the first byte)"
	case encStartTLS:
		return "StartTLS (upgraded to TLS)"
	default:
		return "None — traffic, including the bind password, is plaintext"
	}
}

func serverInfoConfig() plugin.ObjectDetailConfig {
	return plugin.ObjectDetailConfig{Sections: []plugin.ObjectDetailSection{
		{Title: "Connection", Fields: []plugin.ObjectDetailField{
			{Key: "host", Label: "Host", Copy: true},
			{Key: "port", Label: "Port"},
			{Key: "encryption", Label: "Encryption"},
			{Key: "bindDN", Label: "Bound as", Copy: true},
			{Key: "baseDN", Label: "Base DN", Copy: true},
			{Key: "readOnly", Label: "Read-only", Type: plugin.ColumnBool},
		}},
		{Title: "TLS", Fields: []plugin.ObjectDetailField{
			{Key: "tlsVersion", Label: "Version", EmptyText: "Not encrypted"},
			{Key: "cipher", Label: "Cipher suite", EmptyText: "None"},
			{Key: "certSubject", Label: "Certificate", EmptyText: "None presented"},
			{Key: "certIssuer", Label: "Issuer", EmptyText: "None"},
			{Key: "verified", Label: "Certificate verified", Type: plugin.ColumnBool},
			{Key: "certNotAfter", Label: "Expires", Type: plugin.ColumnDateTime},
			{Key: "certNames", Label: "Names"},
		}},
		{Title: "Server", Fields: []plugin.ObjectDetailField{
			{Key: "vendor", Label: "Vendor"},
			{Key: "dnsHostName", Label: "DNS name"},
			{Key: "ldapVersions", Label: "LDAP versions"},
			{Key: "namingContexts", Label: "Naming contexts"},
			{Key: "saslMechanisms", Label: "SASL mechanisms"},
			{Key: "controls", Label: "Controls"},
			{Key: "extensions", Label: "Extensions"},
		}},
	}, RawToggle: true}
}
