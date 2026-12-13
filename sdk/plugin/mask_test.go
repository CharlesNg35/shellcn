package plugin

import (
	"errors"
	"testing"
)

func TestMaskCredentialsKeepsTheStringReadable(t *testing.T) {
	cases := map[string]string{
		"postgres://app:s3cret@db:5432/prod":                      "postgres://app:********@db:5432/prod",
		"mongodb+srv://ops:p@ss:word@cluster0.example.net/?ssl=1": "mongodb+srv://ops:********@cluster0.example.net/?ssl=1",
		"redis://:hunter2@cache:6379/0":                           "redis://:********@cache:6379/0",
		"amqp://guest:guest@mq/ and https://u:x@h/p":              "amqp://guest:********@mq/ and https://u:********@h/p",
		"Server=db;User Id=sa;Password=Pa55;Encrypt=true":         "Server=db;User Id=sa;Password=********;Encrypt=true",
		"host=db user=app password='two words' sslmode=require":   "host=db user=app password=******** sslmode=require",
		"https://api.example.com/v1?api_key=abc123&limit=5":       "https://api.example.com/v1?api_key=********&limit=5",
		"https://blob.example.net/c/f?sv=2024&sig=AbC%2Bd":        "https://blob.example.net/c/f?sv=2024&sig=********",
		"ssh://deploy@git.example.com/repo.git":                   "ssh://deploy@git.example.com/repo.git",
		"user@example.com":                                        "user@example.com",
		"a=b c=d":                                                 "a=b c=d",
		"plain text":                                              "plain text",
		"tokens=5 passwords_rotated=true":                         "tokens=5 passwords_rotated=true",
	}
	for in, want := range cases {
		got := MaskCredentials(in)
		if got != want {
			t.Errorf("MaskCredentials(%q) = %q, want %q", in, got, want)
		}
		if again := MaskCredentials(got); again != got {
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
