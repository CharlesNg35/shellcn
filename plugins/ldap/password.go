package ldap

import (
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // {SSHA} is the only salted hash some directories accept.
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	"hash"
	"strings"
	"unicode/utf16"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

const (
	hashServer  = "server"
	hashSSHA512 = "ssha512"
	hashSSHA256 = "ssha256"
	hashSSHA    = "ssha"
)

func passwordSchema() *plugin.Schema {
	return &plugin.Schema{Groups: []plugin.Group{{Name: "Password", Fields: []plugin.Field{
		{Key: "password", Label: "New password", Type: plugin.FieldPassword, Required: true, Help: "Sent to the directory only; never stored or logged by the gateway."},
		{Key: "hashing", Label: "Hashing", Type: plugin.FieldSelect, Default: hashServer, Options: []plugin.Option{
			{Label: "Server policy (Password Modify operation)", Value: hashServer},
			{Label: "Salted SHA-512 {SSHA512}", Value: hashSSHA512},
			{Label: "Salted SHA-256 {SSHA256}", Value: hashSSHA256},
			{Label: "Salted SHA-1 {SSHA}", Value: hashSSHA},
		}, Help: "Server policy lets the directory hash with its configured scheme and enforce its password policy. OpenLDAP accepts the SHA-2 forms only with its pw-sha2 module. Active Directory always sets unicodePwd and needs LDAPS or StartTLS."},
	}}}}
}

// sshaHash is the {SSHAx} userPassword form: base64(digest(password+salt)+salt).
func sshaHash(scheme, password string, salt []byte) (string, error) {
	var h hash.Hash
	var label string
	switch scheme {
	case hashSSHA512:
		h, label = sha512.New(), "{SSHA512}"
	case hashSSHA256:
		h, label = sha256.New(), "{SSHA256}"
	case hashSSHA:
		h, label = sha1.New(), "{SSHA}" //nolint:gosec // see import
	default:
		return "", fmt.Errorf("%w: unknown hashing %q", plugin.ErrInvalidInput, scheme)
	}
	h.Write([]byte(password))
	h.Write(salt)
	return label + base64.StdEncoding.EncodeToString(append(h.Sum(nil), salt...)), nil
}

// adPassword is unicodePwd's value: the quoted password in UTF-16LE.
func adPassword(password string) []byte {
	units := utf16.Encode([]rune(`"` + password + `"`))
	out := make([]byte, 0, len(units)*2)
	for _, u := range units {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

func setPassword(rc *plugin.RequestContext) (any, error) {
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
		Password string `json:"password" validate:"required"`
		Hashing  string `json:"hashing"`
	}
	if err := rc.Bind(&req); err != nil {
		return nil, err
	}
	if req.Password == "" {
		return nil, fieldError("password", "Enter a password.")
	}
	if s.isActiveDirectory() {
		if !s.secure() {
			return nil, plugin.Explain(plugin.ErrInvalidInput, "Active Directory only accepts a password over an encrypted connection. Set the connection to LDAPS or StartTLS.")
		}
		m := ldapv3.NewModifyRequest(dn, nil)
		m.Replace("unicodePwd", []string{string(adPassword(req.Password))})
		return actionResult{OK: true}, ldapErr(s.conn.Modify(m))
	}
	switch strings.TrimSpace(req.Hashing) {
	case "", hashServer:
		if _, err := s.conn.PasswordModify(ldapv3.NewPasswordModifyRequest(dn, "", req.Password)); err != nil {
			if ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultProtocolError) || ldapv3.IsErrorWithCode(err, ldapv3.LDAPResultUnwillingToPerform) {
				return nil, plugin.Explain(plugin.ErrNotSupported, "This directory does not support the Password Modify operation. Pick a salted SHA hashing instead.")
			}
			return nil, ldapErr(err)
		}
	default:
		salt := make([]byte, 16)
		if _, err := rand.Read(salt); err != nil {
			return nil, err
		}
		hashed, err := sshaHash(req.Hashing, req.Password, salt)
		if err != nil {
			return nil, err
		}
		m := ldapv3.NewModifyRequest(dn, nil)
		m.Replace("userPassword", []string{hashed})
		if err := s.conn.Modify(m); err != nil {
			return nil, ldapErr(err)
		}
	}
	return actionResult{OK: true}, nil
}

func fieldError(field, msg string) error {
	return &plugin.ValidationError{Fields: []plugin.FieldError{{Field: field, Path: field, Message: msg}}}
}
