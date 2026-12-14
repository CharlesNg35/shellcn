package plugin

import (
	"errors"
	"testing"
)

func TestMaskSecretValueKeepsTheStringReadable(t *testing.T) {
	cases := map[string]string{
		"postgres://app:s3cret@db:5432/prod":                      "postgres://app:********@db:5432/prod",
		"mongodb+srv://ops:p@ss:word@cluster0.example.net/?ssl=1": "mongodb+srv://ops:********@cluster0.example.net/?ssl=1",
		"redis://:hunter2@cache:6379/0":                           "redis://:********@cache:6379/0",
		"amqp://guest:guest@mq/ and https://u:x@h/p":              "amqp://guest:********@mq/ and https://u:********@h/p",
		"Server=db;User Id=sa;Password=Pa55;Encrypt=true":         "Server=db;User Id=sa;Password=********;Encrypt=true",
		"host=db user=app password='two words' sslmode=require":   "host=db user=app password='********' sslmode=require",
		"https://api.example.com/v1?api_key=abc123&limit=5":       "https://api.example.com/v1?api_key=********&limit=5",
		"https://blob.example.net/c/f?sv=2024&sig=AbC%2Bd":        "https://blob.example.net/c/f?sv=2024&sig=********",
		"ssh://deploy@git.example.com/repo.git":                   "ssh://deploy@git.example.com/repo.git",
		"user@example.com":                                        "user@example.com",
		"a=b c=d":                                                 "a=b c=d",
		"plain text":                                              "plain text",
		"tokens=5 passwords_rotated=true":                         "tokens=5 passwords_rotated=true",
		"PGPASSWORD=zzz psql -h db":                               "PGPASSWORD=******** psql -h db",
		"export AWS_SECRET_ACCESS_KEY=abc123":                     "export AWS_SECRET_ACCESS_KEY=********",
		"MYSQL_PWD=x mysql":                                       "MYSQL_PWD=******** mysql",
		"https://b.s3.amazonaws.com/k?X-Amz-Algorithm=AWS4&X-Amz-Credential=AKIA/2024&X-Amz-Signature=deadbeef": "https://b.s3.amazonaws.com/k?X-Amz-Algorithm=AWS4&X-Amz-Credential=********&X-Amz-Signature=********",
		`{"PGPASSWORD":"zzz","user":"app"}`:                   `{"PGPASSWORD":"********","user":"app"}`,
		"psql --password hunter2 -U app":                      "psql --password ******** -U app",
		"cli --token=t0k":                                     "cli --token=********",
		"Authorization: Bearer eyJhbGciOi.J9.x":               "Authorization: Bearer ********",
		"authorization: Basic dXNlcjpwdw==":                   "authorization: Basic ********",
		"curl -H 'Authorization: token ghp_x'":                "curl -H 'Authorization: token ********'",
		"pass=a pw=b auth=c":                                  "pass=******** pw=******** auth=********",
		"redis://:s3cret/x@host:6379":                         "redis://:********@host:6379",
		"bypass=1 design=2 oauth_state=3":                     "bypass=1 design=2 oauth_state=3",
		"env: {DB_PASSWORD: s3cret, LOG: debug}":              "env: {DB_PASSWORD: ********, LOG: debug}",
		`{"env":{"API_TOKEN":"t0k"},"name":"web"}`:            `{"env":{"API_TOKEN":"********"},"name":"web"}`,
		"OPTS=password=x":                                     "OPTS=password=********",
		`JAVA_OPTS="-Dx=1 db.password=x"`:                     `JAVA_OPTS="-Dx=1 db.password=********"`,
		"key sk-proj-abcdefghijklmnop1234 here":               "key sk-proj-******** here",
		"sk_live_abcdefghijklmnopqrstu":                       "sk_live_********",
		"ghp_abcdefghijklmnopqrstuvwxyz0123456789":            "ghp_********",
		"github_pat_11ABCDEFG0123456789_abcdef":               "github_pat_********",
		"xoxb-1234567890-abcdefghij":                          "xoxb-********",
		"https://hooks.slack.com/services/T000/B000/XXXXXXXX": "https://hooks.slack.com/services/********",
		"bot 123456789:AAHdqTcvCH1vGWJxfSeofSAs0K5PALDsaw":    "bot 123456789:********",
		"sk-learn is a library":                               "sk-learn is a library",
		"at 12:30:00 the job ran":                             "at 12:30:00 the job ran",
		"tls.key: -----BEGIN RSA PRIVATE KEY-----\nMIIEow\nabc==\n-----END RSA PRIVATE KEY-----\nend": "tls.key: -----BEGIN RSA PRIVATE KEY-----********-----END RSA PRIVATE KEY-----\nend",
		"-----BEGIN OPENSSH PRIVATE KEY-----\nb3Blbn":                                                 "-----BEGIN OPENSSH PRIVATE KEY-----********-----END OPENSSH PRIVATE KEY-----",
		"-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----":                                "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----",
		"postgres://u:pw@db/app":                           "postgres://u:********@db/app",
		"host=db password=pw1 dbname=app":                  "host=db password=******** dbname=app",
		"host=db pwd=pw1":                                  "host=db pwd=********",
		"DB_PASS=x SMTP_PWD=y GITHUB_TOKEN=z STRIPE_KEY=k": "DB_PASS=******** SMTP_PWD=******** GITHUB_TOKEN=******** STRIPE_KEY=********",
		"PUBLIC_KEY=k key_id=7":                            "PUBLIC_KEY=k key_id=7",
	}
	for in, want := range cases {
		got := MaskSecretValue(in)
		if got != want {
			t.Errorf("MaskSecretValue(%q) = %q, want %q", in, got, want)
		}
		if again := MaskSecretValue(got); again != got {
			t.Errorf("masking %q again changed it to %q", got, again)
		}
	}
}

func TestRedactCredentialsMasksOnlyTheSecretPart(t *testing.T) {
	result := map[string]any{"items": []any{
		map[string]any{"name": "DATABASE_URL", "value": "postgres://app:s3cret@db/prod"},
		map[string]any{"name": "PORT", "value": 8080},
	}}
	got, err := RedactResult(result, Redaction{Credentials: []string{"value"}})
	if err != nil {
		t.Fatal(err)
	}
	items := got.(map[string]any)["items"].([]any)
	if v := items[0].(map[string]any)["value"]; v != "postgres://app:********@db/prod" {
		t.Fatalf("url = %v", v)
	}
	if v := items[1].(map[string]any)["value"]; v != float64(8080) {
		t.Fatalf("a non-string value changed: %v", v)
	}
	body := []byte(`{"value":"postgres://app:********@db/prod"}`)
	if !EchoesRedactedValue(body, Redaction{Credentials: []string{"value"}}) {
		t.Fatal("a write echoing the masked URL is not caught")
	}
	if EchoesRedactedValue([]byte(`{"value":"postgres://app:new@db/prod"}`), Redaction{Credentials: []string{"value"}}) {
		t.Fatal("a write with a new password is refused")
	}
}

func TestColumnMask(t *testing.T) {
	mask := DefaultColumnMask()
	for _, column := range []string{"password_hash", "api_key", "session", "session_id", "sessionid", "session_key", "session_token", "session_data", "PHPSESSID", "auth_cookie"} {
		if !mask.Masks(column) {
			t.Errorf("%q is not masked", column)
		}
	}
	for _, column := range []string{"username", "@@session.transaction_read_only", "@@SESSION.sql_mode", "session_user", "last_session_at", "sessions_count"} {
		if mask.Masks(column) {
			t.Errorf("%q is masked", column)
		}
	}

	rows := [][]any{{"alice", "plain", nil}}
	got := mask.MaskRows([]string{"username", "password_hash", "api_key"}, rows)
	if got[0][0] != "alice" || got[0][1] != RedactedValue || got[0][2] != nil {
		t.Fatalf("MaskRows = %#v", got)
	}
	if rows[0][1] != "plain" {
		t.Fatalf("MaskRows changed its input: %#v", rows)
	}

	records := []TableRow{{"name": "alice", "token": "t", RowKey: map[string]any{"token": "t"}}}
	mask.MaskRecords(records)
	if records[0]["token"] != RedactedValue || records[0]["name"] != "alice" || records[0][RowKey] == RedactedValue {
		t.Fatalf("MaskRecords = %#v", records)
	}
	if !mask.MasksAny([]string{"id", "api_key"}) || mask.MasksAny([]string{"id"}) {
		t.Fatal("MasksAny")
	}
}

func TestParseColumnMaskFailsClosed(t *testing.T) {
	m, err := ParseColumnMask("  ")
	if err != nil || len(m) != len(DefaultColumnMask()) {
		t.Fatalf("empty setting: %v %v", m, err)
	}
	m, err = ParseColumnMask("^ssn$\ncard_number")
	if err != nil || !m.Masks("ssn") || !m.Masks("card_number") || m.Masks("password") {
		t.Fatalf("custom setting: %v %v", m, err)
	}
	if _, err := ParseColumnMask("pass(word"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("an invalid pattern is accepted: %v", err)
	}
	if !ColumnMask([]string{"pass(word"}).Masks("id") {
		t.Fatal("a mask that does not compile must mask every column")
	}
}

func TestShowOnceRoutesAreWritesThatCreateTheSecret(t *testing.T) {
	var msgs []string
	add := func(f string, _ ...any) { msgs = append(msgs, f) }
	validateShowOnce(Route{ID: "k.list", Method: MethodGet, ShowOnce: []string{"secret"}}, add)
	validateShowOnce(Route{ID: "k.bad", Method: MethodPost, ShowOnce: []string{"a.*"}}, add)
	validateShowOnce(Route{ID: "k.create", Method: MethodPost, ShowOnce: []string{"key.secret"}}, add)
	if len(msgs) != 2 {
		t.Fatalf("got %d problems, want 2: %v", len(msgs), msgs)
	}
}

func TestIsSecretKey(t *testing.T) {
	secret := []string{
		// passwords and passphrases, whatever the case or separator
		"password", "dbPassword", "db_password", "DB-PASSWORD", "postgresPassword", "passwd", "passphrase", "pass_phrase", "htpasswd",
		"pass", "pwd", "pw", "user_pw", "smtp.pwd", "redis.auth.pass", "DB_PASS", "MYSQL_PWD", "auth", "postgresql.auth",
		// secrets, tokens and credentials
		"secret", "client_secret", "SECRET", "apiToken", "api_token", "GITHUB_TOKEN", "credentials", "X-Amz-Credential",
		// keys
		"api_key", "apikey", "apiKey", "accessKey", "s3.accessKey", "secretKey", "secret_key", "AWS_SECRET_ACCESS_KEY", "signingKey", "jwt.signingKey",
		"encryptionKey", "privateKey", "private_key", "auth_key", "masterKey", "license_key", "STRIPE_KEY", "SSH_KEY",
		// sessions, cookies, OTP
		"session", "user_session", "auth_session", "browserSession", "session_id", "sessionid", "session_key", "session_token",
		"session_data", "session_hash", "session_payload", "session_blob", "session_state", "session_value", "PHPSESSID", "auth_cookie", "otp_seed", "otpSeed",
		// header and signature names
		"authorization", "Authorization", "bearer", "jwt", "id_jwt", "signature", "sig", "request_sig", "password_reset_token",
		// plurals of strong words
		"secrets", "helm.secrets", "passwords", "db_passwords", "credentials", "private_keys", "privateKeys", "api_keys", "apiKeys", "apikeys",
		"access_keys", "access_tokens", "accessTokens", "api_tokens", "apiTokens", "refresh_tokens", "cookies",
	}
	plain := []string{
		"public_key", "publicKey", "SSH_PUBLIC_KEY", "key_id", "keyId", "accessKeyId", "primary_key", "PRIMARY_KEY", "foreign_key", "key",
		"tokens", "passwords_rotated", "bypass", "bypass_count", "passenger", "compass", "author", "auth_mode", "oauth_state",
		"session_count", "sessions_total", "email", "name", "pwm_channel", "keyboard", "monkey",
		"password_changed_at", "secret_ttl", "secret_name", "token_type", "token_expires_at", "password_reset_required", "has_password", "is_secret", "passwd_last_set", "cookie_consent", "signature_algorithm", "auth_url", "max_tokens", "maxTokens", "tokens_used", "token_count", "public_keys", "publicKeys", "ssh_public_keys", "key_ids", "primary_keys", "keys", "monkeys",
	}
	for _, name := range secret {
		if !IsSecretKey(name) {
			t.Errorf("%q is not a secret key", name)
		}
	}
	for _, name := range plain {
		if IsSecretKey(name) {
			t.Errorf("%q is a secret key", name)
		}
	}
}

func TestASourceColumnMasksItsAlias(t *testing.T) {
	m := DefaultColumnMask()
	rows := m.MaskSourcedRows([]string{"id", "t1", "t2"}, [][]string{{"id"}, {"api_token"}, nil}, [][]any{{1, "zq-hidden-1", "ZQ"}})
	if rows[0][0] != 1 || rows[0][1] != RedactedValue || rows[0][2] != "ZQ" {
		t.Fatalf("rows %v", rows)
	}
}
