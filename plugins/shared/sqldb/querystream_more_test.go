package sqldb

import (
	"context"
	"strings"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// cursorConn leaves every read's rows past the limit in a cursor, as the
// PostgreSQL connection does inside a transaction.
type cursorConn struct {
	fakeConn
	left int
}

func (c *cursorConn) Run(_ context.Context, statement string, limit int) (StatementResult, error) {
	c.left = 5
	return c.page(statement, limit), nil
}

func (c *cursorConn) FetchMore(_ context.Context, cursor string, limit int) (StatementResult, error) {
	if cursor != "cur" || c.left == 0 {
		return StatementResult{}, ErrRowsGone
	}
	return c.page("SELECT secrets", limit), nil
}

func (c *cursorConn) page(statement string, limit int) StatementResult {
	res := StatementResult{Statement: statement, Columns: []string{"password", "n"}, RowLimit: limit}
	for range min(limit, c.left) {
		res.Rows = append(res.Rows, []any{"secret", c.left})
		c.left--
	}
	if c.left > 0 {
		res.Truncated, res.Cursor = true, "cur"
	}
	return res
}

func TestQueryStreamFetchesMoreRowsOfACursorMasked(t *testing.T) {
	conn := &cursorConn{}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 2, MaskedColumns: plugin.DefaultColumnMask()}, conn)

	frame := send(t, in, out, QueryRequest{Query: "SELECT 1; SELECT secrets", RequestID: "a"})
	statements := frame["statements"].([]any)
	if c := statements[0].(map[string]any)["cursor"]; c != nil {
		t.Fatalf("a statement followed by another kept its cursor %v; the next run closes it", c)
	}
	if c := statements[1].(map[string]any)["cursor"]; c != "cur" {
		t.Fatalf("the last statement's cursor = %v", c)
	}

	page := send(t, in, out, QueryRequest{FetchMore: "cur", RequestID: "b"})
	if page["requestId"] != "b" || page["fetchMore"] != "cur" || page["error"] != nil {
		t.Fatalf("page frame = %#v", page)
	}
	next := page["statements"].([]any)[0].(map[string]any)
	rows := next["rows"].([]any)
	if len(rows) != 2 || rows[0].([]any)[0] != plugin.RedactedValue {
		t.Fatalf("page rows = %#v, want two masked rows", rows)
	}
	if next["cursor"] != "cur" {
		t.Fatalf("a cursor with rows left lost its handle: %#v", next)
	}
	last := send(t, in, out, QueryRequest{FetchMore: "cur", RequestID: "c"})["statements"].([]any)[0].(map[string]any)
	if len(last["rows"].([]any)) != 1 || last["cursor"] != nil {
		t.Fatalf("last page = %#v", last)
	}

	gone := send(t, in, out, QueryRequest{FetchMore: "cur", RequestID: "d"})
	if msg, _ := gone["error"].(string); !strings.Contains(msg, "no longer available") || gone["requestId"] != "d" {
		t.Fatalf("an exhausted cursor answered %#v", gone)
	}
}

func TestQueryStreamFetchMoreWithoutACursorConnection(t *testing.T) {
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 2})
	frame := send(t, in, out, QueryRequest{FetchMore: "anything", RequestID: "x"})
	if msg, _ := frame["error"].(string); !strings.Contains(msg, "no longer available") {
		t.Fatalf("frame = %#v", frame)
	}
}
