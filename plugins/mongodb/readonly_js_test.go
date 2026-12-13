package mongodb

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// The gate runs before the server is contacted, so a session without a
// client is enough to prove a filter never leaves the plugin.
func TestDocumentsFilterRefusesServerSideJavaScriptWhenReadOnly(t *testing.T) {
	params := map[string]string{"database": "shop", "collection": "orders"}
	for _, filter := range []string{
		`{"$where": "sleep(1000) || true"}`,
		`{"$expr": {"$function": {"body": "function() { return true }", "args": [], "lang": "js"}}}`,
		`{"$or": [{"a": 1}, {"$and": [{"$where": "true"}]}]}`,
	} {
		s := &Session{opts: optionsData{ReadOnly: true}}
		rc := plugin.NewRequestContext(context.Background(), plugin.User{}, s, params, url.Values{"filter": {filter}}, nil)
		_, err := listDocuments(rc)
		if !errors.Is(err, plugin.ErrForbidden) || !errors.Is(err, errServerJS) {
			t.Fatalf("%s: err = %v, want the read-only refusal", filter, err)
		}
	}
}

func TestReadOnlyQueryOnlyGatesReadOnlySessions(t *testing.T) {
	filter, err := filterDocument(`{"$where": "true"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := readOnlyQuery(&Session{opts: optionsData{ReadOnly: false}}, filter); err != nil {
		t.Fatalf("a writable connection may run JavaScript: %v", err)
	}
	plain, _ := filterDocument(`{"note": "$where is just text here", "where": 1}`)
	if err := readOnlyQuery(&Session{opts: optionsData{ReadOnly: true}}, plain); err != nil {
		t.Fatalf("a plain filter was refused: %v", err)
	}
}
