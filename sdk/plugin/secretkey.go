package plugin

import (
	"strings"
	"unicode"
)

// IsSecretKey reports whether a key, field or column name marks its value as
// a secret. It is the one list the SDK masks by: query and grid columns
// (DefaultColumnMask), keyed values inside a string (MaskSecretValue), and a
// plugin's own structured data (configuration values, env pairs). Names are
// compared word by word whatever their case or separator, so dbPassword,
// db_password, DB-PASSWORD and DB_PASSWORD read alike.
//
// A name is secret when:
//   - any word is password, passwd, passphrase, secret, token, credential(s),
//     htpasswd or cookie;
//   - its last word is pass, pwd, pw or auth (MYSQL_PWD, redis.auth.pass);
//   - it ends in a secret key: api, access, secret, signing, encryption,
//     private, auth, master, license or client key (accessKey, private_key),
//     or, written env-style in capitals, in any _KEY but a public, primary or
//     foreign one;
//   - it is a session name: session, a session id, key, token, data, hash,
//     payload or value, sessid (PHPSESSID); or an OTP seed.
//
// Names that only look similar stay readable: public_key, key_id,
// primary_key, tokens, bypass, passenger, session_count.
func IsSecretKey(name string) bool {
	words := keyWords(name)
	if len(words) == 0 {
		return false
	}
	joined := strings.Join(words, "")
	for _, w := range words {
		switch w {
		case "password", "passwd", "passphrase", "secret", "token", "credential", "credentials", "htpasswd", "cookie":
			return true
		}
		if strings.Contains(w, "sessid") {
			return true
		}
	}
	last := words[len(words)-1]
	switch last {
	case "pass", "pwd", "pw", "auth", "session":
		return true
	}
	for _, phrase := range []string{"password", "passwd", "passphrase", "apikey", "otpseed", "sessionid"} {
		if strings.HasSuffix(joined, phrase) {
			return true
		}
	}
	if len(words) >= 2 && words[len(words)-2] == "session" {
		switch last {
		case "id", "key", "token", "data", "hash", "payload", "value":
			return true
		}
	}
	if len(words) >= 2 && words[len(words)-2] == "otp" && last == "seed" {
		return true
	}
	return secretKeyName(name, words, joined)
}

var secretKeyKinds = []string{"api", "access", "secret", "signing", "encryption", "private", "auth", "master", "license", "client"}

func secretKeyName(name string, words []string, joined string) bool {
	for _, kind := range secretKeyKinds {
		if strings.HasSuffix(joined, kind+"key") {
			return true
		}
	}
	last := words[len(words)-1]
	if last != "key" || len(words) < 2 || !envStyle(name) {
		return false
	}
	switch words[len(words)-2] {
	case "public", "primary", "foreign", "sort", "partition", "cache", "idempotency":
		return false
	}
	return true
}

// envStyle reports a name written in capitals, as environment variables are.
func envStyle(name string) bool {
	hasLetter := false
	for _, r := range name {
		if unicode.IsLower(r) {
			return false
		}
		if unicode.IsUpper(r) {
			hasLetter = true
		}
	}
	return hasLetter
}

// keyWords splits a name into lower-case words at separators and camelCase
// boundaries: "s3.secretKey" reads s3, secret, key; "HTTPToken" http, token.
func keyWords(name string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && len(cur) > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || unicode.IsUpper(prev) && nextLower {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}
