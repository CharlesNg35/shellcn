package mongodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// callWithoutServer runs a route on a read-only session that has no client:
// the gate must answer before the route touches the server, and a route that
// gets past it fails here as a plain assertion instead of a nil-client panic.
func callWithoutServer(t *testing.T, route func(*plugin.RequestContext) (any, error), params map[string]string, query url.Values) (err error) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the request reached the server instead of being refused: %v", r)
		}
	}()
	s := &Session{opts: optionsData{ReadOnly: true}}
	_, err = route(plugin.NewRequestContext(context.Background(), plugin.User{}, s, params, query, nil))
	return err
}

func refused(t *testing.T, what string, err error) {
	t.Helper()
	if !errors.Is(err, plugin.ErrForbidden) || !errors.Is(err, errServerJS) {
		t.Fatalf("%s: err = %v, want the read-only refusal of server-side JavaScript", what, err)
	}
}

func TestDocumentsFilterRefusesServerSideJavaScriptWhenReadOnly(t *testing.T) {
	params := map[string]string{"database": "shop", "collection": "orders"}
	for _, filter := range []string{
		`{"$where": "sleep(1000) || true"}`,
		`{"$expr": {"$function": {"body": "function() { return true }", "args": [], "lang": "js"}}}`,
		`{"$or": [{"a": 1}, {"$and": [{"$where": "true"}]}]}`,
	} {
		refused(t, filter, callWithoutServer(t, listDocuments, params, url.Values{"filter": {filter}}))
	}
}

func TestDocumentReadsRefuseServerSideJavaScriptWhenReadOnly(t *testing.T) {
	raw, err := json.Marshal(map[string]any{
		"database":   "shop",
		"collection": "orders",
		"id":         json.RawMessage(`{"_id": {"$expr": {"$function": {"body": "f", "args": [], "lang": "js"}}}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]string{"id": base64.RawURLEncoding.EncodeToString(raw)}
	refused(t, "read", callWithoutServer(t, readDocument, params, nil))
	refused(t, "source", callWithoutServer(t, readDocumentSource, params, nil))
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
