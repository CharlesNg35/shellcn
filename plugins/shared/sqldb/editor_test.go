package sqldb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestSplitStatementSpansPointIntoTheScript(t *testing.T) {
	script := "  SELECT 1;\n-- note\nSELECT $$a;b$$ ;  \n\nSELECT 'é'"
	spans := SplitStatementSpans(PostgresSyntax, script)
	want := []string{"SELECT 1", "-- note\nSELECT $$a;b$$", "SELECT 'é'"}
	if len(spans) != len(want) {
		t.Fatalf("spans = %#v", spans)
	}
	for i, sp := range spans {
		if sp.Text != want[i] || script[sp.Start:sp.End] != sp.Text {
			t.Fatalf("span %d = %#v, want %q", i, sp, want[i])
		}
	}
}

func TestStatementAtPicksTheStatementUnderTheCursor(t *testing.T) {
	script := "SELECT 1;   \nSELECT 2;\n\n\nSELECT 3"
	spans := SplitStatementSpans(PostgresSyntax, script)
	cases := []struct {
		cursor int
		want   int
	}{
		{0, 0},
		{3, 0},
		{len("SELECT 1;"), 0},
		{len("SELECT 1;   "), 0},
		{strings.Index(script, "SELECT 2") + 2, 1},
		{strings.Index(script, "SELECT 2;") + len("SELECT 2;"), 1},
		{strings.Index(script, "\n\n") + 1, 2},
		{len(script), 2},
	}
	for _, c := range cases {
		if got := StatementAt(script, spans, c.cursor); got != c.want {
			t.Fatalf("cursor %d: got %d want %d", c.cursor, got, c.want)
		}
	}
}

func TestStatementAtKeepsATrailingCommentWithItsStatement(t *testing.T) {
	script := "SELECT 1; -- first\nSELECT 2; /* second */ \n-- about three\nSELECT 3"
	spans := SplitStatementSpans(PostgresSyntax, script)
	cases := map[int]int{
		strings.Index(script, "first") + 2:       0,
		strings.Index(script, "-- first"):        0,
		strings.Index(script, "second") + 1:      1,
		strings.Index(script, "*/ ") + 3:         1,
		strings.Index(script, "about three") + 3: 2,
		strings.Index(script, "SELECT 3") + 2:    2,
		strings.Index(script, "SELECT 2") + 2:    1,
		strings.Index(script, "SELECT 1") + 2:    0,
	}
	for cursor, want := range cases {
		if got := StatementAt(script, spans, cursor); got != want {
			t.Errorf("cursor %d (%q): got %d want %d", cursor, script[cursor:min(cursor+8, len(script))], got, want)
		}
	}
	inline := "SELECT 1; /* c */ SELECT 2"
	if got := StatementAt(inline, SplitStatementSpans(PostgresSyntax, inline), len(inline)-2); got != 1 {
		t.Errorf("a statement after an inline comment: got %d want 1", got)
	}
}

func TestUTF16OffsetsCountSurrogatePairs(t *testing.T) {
	s := "a😀b"
	if utf16Len(s) != 4 {
		t.Fatalf("utf16Len = %d", utf16Len(s))
	}
	if got := byteOffset(s, 3); s[got:] != "b" {
		t.Fatalf("byteOffset(3) = %d", got)
	}
	if RuneOffset("aéb", 3) != len("aé") {
		t.Fatalf("RuneOffset = %d", RuneOffset("aéb", 3))
	}
}

func TestQueryStreamRunsOnlyTheStatementAtTheCursor(t *testing.T) {
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 10})
	script := "SELECT 1;\n😀 ;\nSELECT 2;\nSELECT 3"
	cursor := utf16Len(script[:strings.Index(script, "SELECT 2")+1])
	frame := send(t, in, out, QueryRequest{Query: script, Cursor: &cursor})
	if frame["error"] != nil {
		t.Fatalf("frame = %#v", frame)
	}
	if got := strings.Join(conn.ran, "|"); got != "SELECT 2" {
		t.Fatalf("ran %q, want only the statement at the cursor", got)
	}
	stmts := frame["statements"].([]any)
	r := stmts[0].(map[string]any)["range"].(map[string]any)
	from := utf16Len(script[:strings.Index(script, "SELECT 2")])
	if r["from"] != float64(from) || r["to"] != float64(from+len("SELECT 2")) {
		t.Fatalf("range = %#v, want from %d", r, from)
	}
}

func TestQueryStreamErrorFrameLocatesTheError(t *testing.T) {
	locate := func(_ error, statement string) (ErrorLocation, bool) {
		if strings.Contains(statement, "boom") {
			return ErrorLocation{Offset: strings.Index(statement, "boom")}, true
		}
		return ErrorLocation{}, false
	}
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, Locate: locate})
	script := "SELECT 1;\nSELECT boom FROM t"
	frame := send(t, in, out, QueryRequest{Query: script})
	sr := frame["statementRange"].(map[string]any)
	er := frame["errorRange"].(map[string]any)
	at := strings.Index(script, "boom")
	if sr["from"] != float64(strings.Index(script, "SELECT boom")) || er["from"] != float64(at) || er["to"] != float64(at+4) {
		t.Fatalf("statementRange=%#v errorRange=%#v", sr, er)
	}
}

// errConn fails each statement the way its text names.
type errConn struct{ fakeConn }

func (c *errConn) Run(_ context.Context, statement string, _ int) (StatementResult, error) {
	switch statement {
	case "typed":
		return StatementResult{}, fmt.Errorf("%w: ERROR: relation \"nope\" does not exist", plugin.ErrUnavailable)
	default:
		return StatementResult{}, errors.New("dial tcp 10.0.4.7:5432: password authentication failed for user admin")
	}
}

// A console shows a typed driver error without its sentinel prefix; an
// untyped one is internal and shows only its status and the ref of its audit
// row.
func TestQueryStreamErrorFramesFollowThePublicErrorRule(t *testing.T) {
	q := QueryStream{Syntax: PostgresSyntax}
	q.Open = func(context.Context) (QueryConn, error) { return &errConn{}, nil }
	var mu sync.Mutex
	var refs []string
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil).
		WithAuditHook(func(_ context.Context, _ plugin.AuditResult, params map[string]string, _ error) {
			mu.Lock()
			refs = append(refs, params["ref"])
			mu.Unlock()
		})
	client, in, out := newPipeClient(t)
	done := make(chan struct{})
	go func() { _ = q.Serve(rc, client); close(done) }()
	t.Cleanup(func() { _ = in.Close(); <-done })
	if info := readFrame(t, out); info["info"] == nil {
		t.Fatalf("first frame = %v, want the stream info", info)
	}

	if frame := send(t, in, out, QueryRequest{Query: "typed"}); frame["error"] != `ERROR: relation "nope" does not exist` {
		t.Errorf("typed error = %v", frame["error"])
	}
	frame := send(t, in, out, QueryRequest{Query: "dial"})
	mu.Lock()
	defer mu.Unlock()
	if len(refs) != 2 || refs[0] != "" || refs[1] == "" || frame["error"] != "Internal Server Error (ref "+refs[1]+")" {
		t.Errorf("internal error frame = %v, audited refs %q", frame["error"], refs)
	}
}

type fakeExplainer struct{}

func (fakeExplainer) Statement(statement string, mode ExplainMode) (string, error) {
	if mode == ExplainAnalyze {
		return "EXPLAIN ANALYZE " + statement, nil
	}
	return "EXPLAIN " + statement, nil
}

func (fakeExplainer) Parse(result StatementResult, mode ExplainMode) (*Plan, error) {
	if len(result.Rows) == 0 {
		return nil, errors.New("no plan")
	}
	return &Plan{Analyze: mode == ExplainAnalyze, Nodes: []PlanNode{{Title: result.Statement}}}, nil
}

func TestQueryStreamExplainRunsTheExplainStatement(t *testing.T) {
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, Explainer: fakeExplainer{}})
	cursor := 1
	frame := send(t, in, out, QueryRequest{Query: "SELECT 1; SELECT 2", Cursor: &cursor, Explain: ExplainPlan})
	plan, ok := frame["plan"].(map[string]any)
	if !ok || frame["error"] != nil {
		t.Fatalf("frame = %#v", frame)
	}
	if got := strings.Join(conn.ran, "|"); got != "EXPLAIN SELECT 1" {
		t.Fatalf("ran %q", got)
	}
	if plan["nodes"].([]any)[0].(map[string]any)["title"] != "EXPLAIN SELECT 1" {
		t.Fatalf("plan = %#v", plan)
	}
}

func TestQueryStreamExplainAnalyzeRespectsReadOnlyMode(t *testing.T) {
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, ReadOnly: true, Explainer: fakeExplainer{}})
	frame := send(t, in, out, QueryRequest{Query: "DELETE FROM t", Explain: ExplainAnalyze})
	if !strings.Contains(fmt.Sprint(frame["error"]), "read-only") || len(conn.ran) != 0 {
		t.Fatalf("frame = %#v ran=%v", frame, conn.ran)
	}
	frame = send(t, in, out, QueryRequest{Query: "SELECT 1; SELECT 2", Explain: ExplainPlan})
	if !strings.Contains(fmt.Sprint(frame["error"]), "one statement") {
		t.Fatalf("frame = %#v", frame)
	}
}

func TestQueryStreamExplainAnalyzeOfAWriteSaysItExecutes(t *testing.T) {
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, RequireConfirm: true, ConfirmMessage: "review", Explainer: fakeExplainer{}})
	frame := send(t, in, out, QueryRequest{Query: "DELETE FROM t", Explain: ExplainAnalyze})
	if frame["requiresConfirmation"] != true || !strings.Contains(fmt.Sprint(frame["confirmMessage"]), "executes the statement") || len(conn.ran) != 0 {
		t.Fatalf("frame = %#v ran=%v", frame, conn.ran)
	}
	frame = send(t, in, out, QueryRequest{Query: "DELETE FROM t"})
	if frame["confirmMessage"] != "review" {
		t.Fatalf("plain run confirm = %#v", frame)
	}
}

func TestQueryStreamExplainNeedsAnExplainer(t *testing.T) {
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax})
	frame := send(t, in, out, QueryRequest{Query: "SELECT 1", Explain: ExplainPlan})
	if !strings.Contains(fmt.Sprint(frame["error"]), "plan") {
		t.Fatalf("frame = %#v", frame)
	}
}
