package sqldb

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

type fakeConn struct {
	mu     sync.Mutex
	ran    []string
	block  chan struct{}
	closed bool
}

func (c *fakeConn) Run(ctx context.Context, statement string, limit int) (StatementResult, error) {
	c.mu.Lock()
	c.ran = append(c.ran, statement)
	block := c.block
	c.mu.Unlock()
	if strings.Contains(statement, "sleep") && block != nil {
		close(block)
		<-ctx.Done()
		return StatementResult{}, ctx.Err()
	}
	if strings.Contains(statement, "boom") {
		return StatementResult{}, errors.New("syntax error")
	}
	return StatementResult{Statement: statement, Columns: []string{"password", "n"}, Rows: [][]any{{"secret", 1}}, RowLimit: limit}, nil
}

func (c *fakeConn) Broken() bool { return false }
func (c *fakeConn) Close() error { c.closed = true; return nil }

// pipeClient feeds request frames to the stream and collects response frames.
type pipeClient struct {
	io.Reader
	w      *io.PipeWriter
	out    *io.PipeReader
	ctx    context.Context
	closer func()
}

func newPipeClient(t *testing.T) (*pipeClient, *io.PipeWriter, *bufio.Scanner) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	c := &pipeClient{Reader: inR, w: outW, out: outR, ctx: ctx, closer: cancel}
	return c, inW, bufio.NewScanner(outR)
}

func (c *pipeClient) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c *pipeClient) Close() error                { c.closer(); return nil }
func (c *pipeClient) Context() context.Context    { return c.ctx }

func serveFake(t *testing.T, q QueryStream) (*fakeConn, *io.PipeWriter, *bufio.Scanner, *int) {
	t.Helper()
	conn := &fakeConn{}
	opens := 0
	q.Open = func(context.Context) (QueryConn, error) { opens++; return conn, nil }
	client, in, out := newPipeClient(t)
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	done := make(chan struct{})
	go func() { _ = q.Serve(rc, client); close(done) }()
	t.Cleanup(func() { _ = in.Close(); <-done })
	return conn, in, out, &opens
}

func send(t *testing.T, in *io.PipeWriter, out *bufio.Scanner, req QueryRequest) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(req)
	if _, err := in.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
	if !out.Scan() {
		t.Fatal("no response frame")
	}
	var frame map[string]any
	if err := json.Unmarshal(out.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestQueryStreamPinsOneConnectionAcrossRuns(t *testing.T) {
	conn, in, out, opens := serveFake(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 10, RedactPatterns: DefaultRedactColumnPatterns()})
	frame := send(t, in, out, QueryRequest{Query: "BEGIN; SELECT 1", RequestID: "a"})
	if frame["requestId"] != "a" || frame["error"] != nil {
		t.Fatalf("frame = %#v", frame)
	}
	if rows := frame["rows"].([]any); rows[0].([]any)[0] != RedactedValue {
		t.Fatalf("password column not redacted: %#v", rows)
	}
	send(t, in, out, QueryRequest{Query: "ROLLBACK", RequestID: "b"})
	if *opens != 1 {
		t.Fatalf("opened %d connections, want one pinned connection", *opens)
	}
	if got := strings.Join(conn.ran, "|"); got != "BEGIN|SELECT 1|ROLLBACK" {
		t.Fatalf("ran %q", got)
	}
}

func TestQueryStreamReadOnlyAndConfirmation(t *testing.T) {
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, ReadOnly: true})
	frame := send(t, in, out, QueryRequest{Query: "WITH d AS (DELETE FROM t RETURNING *) SELECT * FROM d", RequestID: "x"})
	if !strings.Contains(frame["error"].(string), "read-only") || frame["requestId"] != "x" {
		t.Fatalf("frame = %#v", frame)
	}
	if len(conn.ran) != 0 {
		t.Fatalf("blocked statement ran: %v", conn.ran)
	}

	conn, in, out, _ = serveFake(t, QueryStream{Syntax: PostgresSyntax, RequireConfirm: true, ConfirmMessage: "review"})
	frame = send(t, in, out, QueryRequest{Query: "/* c */ DROP TABLE t"})
	if frame["requiresConfirmation"] != true || frame["confirmMessage"] != "review" || len(conn.ran) != 0 {
		t.Fatalf("frame = %#v ran=%v", frame, conn.ran)
	}
	frame = send(t, in, out, QueryRequest{Query: "/* c */ DROP TABLE t", Confirm: true})
	if frame["error"] != nil || len(conn.ran) != 1 {
		t.Fatalf("confirmed frame = %#v ran=%v", frame, conn.ran)
	}
}

func TestQueryStreamReportsFailingStatementIndex(t *testing.T) {
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax})
	frame := send(t, in, out, QueryRequest{Query: "SELECT 1; SELECT boom; SELECT 3"})
	if frame["statementIndex"] != float64(1) || len(frame["statements"].([]any)) != 1 {
		t.Fatalf("frame = %#v", frame)
	}
}

func TestQueryStreamCancelsOnlyTheIdentifiedRequest(t *testing.T) {
	reg := NewRequestRegistry()
	other := false
	reg.Track("other-tab", func() { other = true })
	conn, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, Requests: reg, Timeout: time.Minute})
	conn.block = make(chan struct{})
	raw, _ := json.Marshal(QueryRequest{Query: "SELECT sleep", RequestID: "mine"})
	go func() { _, _ = in.Write(append(raw, '\n')) }()
	<-conn.block
	if !reg.Cancel("mine") {
		t.Fatal("request was not tracked")
	}
	if !out.Scan() {
		t.Fatal("no frame")
	}
	var frame map[string]any
	_ = json.Unmarshal(out.Bytes(), &frame)
	if !strings.Contains(frame["error"].(string), "cancelled") || frame["requestId"] != "mine" {
		t.Fatalf("frame = %#v", frame)
	}
	if other {
		t.Fatal("cancel leaked into another tab's request")
	}
}
