package plugin

import (
	"slices"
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
//     payload, value, blob or state, sessid (PHPSESSID); or an OTP seed.
//
// The plural of a strong word counts too (secrets, passwords, privateKeys,
// api_tokens). Names that only look similar stay readable: public_key,
// key_id, primary_key, tokens, max_tokens, bypass, passenger, session_count,
// and a word about the secret rather than the secret itself
// (password_changed_at, token_count, secret_name).
func IsSecretKey(name string) bool {
	words := singular(keyWords(name))
	if len(words) == 0 {
		return false
	}
	if aboutASecret(words) {
		return false
	}
	joined := strings.Join(words, "")
	for i, w := range words {
		switch w {
		case "password", "passwd", "passphrase", "secret", "token", "credential", "credentials", "htpasswd", "cookie":
			if i == len(words)-1 || !slices.Contains(aboutWords, words[i+1]) {
				return true
			}
		}
		if strings.Contains(w, "sessid") {
			return true
		}
	}
	last := words[len(words)-1]
	switch last {
	case "pass", "pwd", "pw", "auth", "session", "authorization", "bearer", "jwt", "signature", "sig":
		return true
	}
	for _, phrase := range []string{"password", "passwd", "passphrase", "apikey", "otpseed", "sessionid"} {
		if strings.HasSuffix(joined, phrase) {
			return true
		}
	}
	if len(words) >= 2 && words[len(words)-2] == "session" {
		switch last {
		case "id", "key", "token", "data", "hash", "payload", "value", "blob", "state":
			return true
		}
	}
	if len(words) >= 2 && words[len(words)-2] == "otp" && last == "seed" {
		return true
	}
	return secretKeyName(name, words, joined)
}

// singular reads the plural of a strong secret word as the word: a
// "secrets" map or "privateKeys" list holds secrets too. A plural token or
// key counts only after a word saying what kind it is (api_tokens,
// access_keys), so max_tokens, tokens and public_keys stay readable.
func singular(words []string) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = w
		prev := ""
		if i > 0 {
			prev = words[i-1]
		}
		switch {
		case w == "secrets" || w == "passwords" || w == "passphrases" || w == "passwds" || w == "cookies":
			out[i] = strings.TrimSuffix(w, "s")
		case strings.HasSuffix(w, "keys") && (slices.Contains(secretKeyKinds, strings.TrimSuffix(w, "keys")) || slices.Contains(secretKeyKinds, prev)):
			out[i] = strings.TrimSuffix(w, "s")
		case strings.HasSuffix(w, "tokens") && (slices.Contains(tokenKinds, strings.TrimSuffix(w, "tokens")) || slices.Contains(tokenKinds, prev)):
			out[i] = strings.TrimSuffix(w, "s")
		}
	}
	return out
}

// aboutWords after a secret word name something about the secret, not the
// secret itself: password_changed_at, token_count, secret_ttl.
var aboutWords = []string{"count", "counts", "total", "used", "rotated", "rotation", "changed", "updated", "created", "expires", "expiry", "expired", "expiration", "at", "age", "ttl", "length", "len", "policy", "type", "kind", "mode", "enabled", "required", "set", "limit", "max", "min", "name", "names", "ref", "path", "file", "consent", "algorithm", "alg", "version", "url", "uri", "endpoint", "hint", "banner", "domain", "samesite", "secure", "httponly"}

// flagWords start a name that says whether something holds a secret, not
// the secret: has_password, is_token_valid.
var flagWords = []string{"has", "is", "needs", "requires", "require", "uses", "use", "allow", "allows", "can", "must", "should"}

// aboutASecret reports a name about a secret rather than holding one: it ends
// in an about word (token_expires_at, password_reset_required,
// passwd_last_set, cookie_consent) or starts with a flag word (has_password).
func aboutASecret(words []string) bool {
	if len(words) < 2 {
		return false
	}
	return slices.Contains(aboutWords, words[len(words)-1]) || slices.Contains(flagWords, words[0])
}

var tokenKinds = []string{"api", "access", "auth", "refresh", "bearer", "session", "oauth", "id", "personal", "bot", "client", "secret", "service", "registration", "bootstrap"}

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
