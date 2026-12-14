package sqldb

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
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
	res := StatementResult{Statement: statement, Columns: []string{"password", "n"}, Rows: [][]any{{"secret", 1}}, RowLimit: limit}
	if strings.HasPrefix(statement, "CALL") {
		res.More = []StatementResult{{Statement: statement, Columns: []string{"api_token"}, Rows: [][]any{{"secret"}}}}
	}
	return res, nil
}

func (c *fakeConn) Broken() bool { return false }

func (c *fakeConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func (c *fakeConn) isClosed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closed
}

// scopedConn supports read-only request scopes, like the PostgreSQL conn.
type scopedConn struct{ fakeConn }

func (c *scopedConn) BeginReadOnly(context.Context) error {
	c.mu.Lock()
	c.ran = append(c.ran, "BEGIN READ ONLY")
	c.mu.Unlock()
	return nil
}

func (c *scopedConn) EndReadOnly() error {
	c.mu.Lock()
	c.ran = append(c.ran, "ROLLBACK")
	c.mu.Unlock()
	return nil
}

// pipeClient feeds request frames to the stream and collects response frames.
type pipeClient struct {
	io.Reader
	in     *io.PipeReader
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
	c := &pipeClient{Reader: inR, in: inR, w: outW, out: outR, ctx: ctx, closer: cancel}
	return c, inW, bufio.NewScanner(outR)
}

func (c *pipeClient) Write(p []byte) (int, error) { return c.w.Write(p) }
func (c *pipeClient) Close() error {
	c.closer()
	_ = c.w.Close()
	return c.in.Close()
}
func (c *pipeClient) Context() context.Context { return c.ctx }

func serveFake(t *testing.T, q QueryStream) (*fakeConn, *io.PipeWriter, *bufio.Scanner, *int) {
	t.Helper()
	conn := &fakeConn{}
	in, out, opens, _ := serveConn(t, q, conn)
	return conn, in, out, opens
}

func serveConn(t *testing.T, q QueryStream, conn QueryConn) (*io.PipeWriter, *bufio.Scanner, *int, <-chan struct{}) {
	t.Helper()
	in, out, opens, done := startConn(t, q, conn)
	if info := readFrame(t, out); info["info"] == nil {
		t.Fatalf("first frame = %v, want the stream info", info)
	}
	return in, out, opens, done
}

func startConn(t *testing.T, q QueryStream, conn QueryConn) (*io.PipeWriter, *bufio.Scanner, *int, <-chan struct{}) {
	t.Helper()
	opens := 0
	q.Open = func(context.Context) (QueryConn, error) { opens++; return conn, nil }
	client, in, out := newPipeClient(t)
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	done := make(chan struct{})
	go func() { _ = q.Serve(rc, client); close(done) }()
	t.Cleanup(func() { _ = in.Close(); <-done })
	return in, out, &opens, done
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
	conn, in, out, opens := serveFake(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 10, MaskedColumns: plugin.DefaultColumnMask()})
	frame := send(t, in, out, QueryRequest{Query: "BEGIN; SELECT 1", RequestID: "a"})
	if frame["requestId"] != "a" || frame["error"] != nil {
		t.Fatalf("frame = %#v", frame)
	}
	if rows := frame["rows"].([]any); rows[0].([]any)[0] != plugin.RedactedValue {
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

func TestQueryStreamRedactsEveryResultSetOfAStatement(t *testing.T) {
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 10, MaskedColumns: plugin.DefaultColumnMask()})
	frame := send(t, in, out, QueryRequest{Query: "CALL two_sets()", RequestID: "c"})
	statements, _ := frame["statements"].([]any)
	if len(statements) != 1 {
		t.Fatalf("frame = %#v", frame)
	}
	more, _ := statements[0].(map[string]any)["more"].([]any)
	if len(more) != 1 {
		t.Fatalf("the second result set is missing: %#v", statements[0])
	}
	if cell := more[0].(map[string]any)["rows"].([]any)[0].([]any)[0]; cell != plugin.RedactedValue {
		t.Fatalf("a secret column in a later result set was sent: %#v", cell)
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
	otherCtx, releaseOther := reg.begin(context.Background(), time.Minute, "other-tab")
	defer releaseOther()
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
	if otherCtx.Err() != nil {
		t.Fatal("cancel leaked into another tab's request")
	}
}

func TestQueryStreamRunsReadOnlyRequestsInAReadOnlyTransaction(t *testing.T) {
	conn := &scopedConn{}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax, ReadOnly: true}, conn)
	frame := send(t, in, out, QueryRequest{Query: "SELECT 1; SELECT 2", RequestID: "a"})
	if frame["error"] != nil {
		t.Fatalf("frame = %#v", frame)
	}
	frame = send(t, in, out, QueryRequest{Query: "SELECT boom", RequestID: "b"})
	if frame["error"] == nil {
		t.Fatalf("frame = %#v", frame)
	}
	frame = send(t, in, out, QueryRequest{Query: "COMMIT; SELECT 3", RequestID: "c"})
	if !strings.Contains(fmt.Sprint(frame["error"]), "transaction") {
		t.Fatalf("transaction control in read-only mode: frame = %#v", frame)
	}
	want := "BEGIN READ ONLY|SELECT 1|ROLLBACK|BEGIN READ ONLY|SELECT 2|ROLLBACK|BEGIN READ ONLY|SELECT boom|ROLLBACK"
	if got := strings.Join(conn.ran, "|"); got != want {
		t.Fatalf("ran %q\nwant %q", got, want)
	}
}

func TestQueryStreamWritableModeHasNoReadOnlyScope(t *testing.T) {
	conn := &scopedConn{}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax}, conn)
	send(t, in, out, QueryRequest{Query: "BEGIN; SELECT 1", RequestID: "a"})
	if got := strings.Join(conn.ran, "|"); got != "BEGIN|SELECT 1" {
		t.Fatalf("ran %q", got)
	}
}

func TestSessionCloseEndsPinnedConnectionsAndStreams(t *testing.T) {
	reg := NewRequestRegistry()
	conn := &fakeConn{}
	in, out, _, done := serveConn(t, QueryStream{Syntax: PostgresSyntax, Requests: reg}, conn)
	send(t, in, out, QueryRequest{Query: "SELECT 1", RequestID: "a"})
	reg.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("query stream kept running after the session closed")
	}
	if !conn.isClosed() {
		t.Fatal("pinned connection outlived the session")
	}
}

func TestClosedSessionRefusesNewPinnedConnections(t *testing.T) {
	reg := NewRequestRegistry()
	reg.Close()
	conn := &fakeConn{}
	_, _, opens, done := startConn(t, QueryStream{Syntax: PostgresSyntax, Requests: reg}, conn)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("a stream on a closed session kept running")
	}
	if *opens != 0 || len(conn.ran) != 0 {
		t.Fatalf("closed session opened %d connections and ran %v", *opens, conn.ran)
	}
}

func TestCancelRequiresARequestID(t *testing.T) {
	reg := NewRequestRegistry()
	ctx, release := reg.begin(context.Background(), time.Minute, "a")
	defer release()
	if reg.Cancel("") || ctx.Err() != nil {
		t.Fatal("an empty request id cancelled running requests")
	}
	handler := CancelHandler(func(*plugin.RequestContext) (*RequestRegistry, error) { return reg, nil })
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, []byte(`{}`))
	if _, err := handler(rc); !errors.Is(err, plugin.ErrInvalidInput) || ctx.Err() != nil {
		t.Fatalf("cancel without id: err = %v cancelled = %v", err, ctx.Err())
	}
}

// txConn reports an open transaction the way a driver would.
type txConn struct {
	fakeConn
	inTx   bool
	syntax Syntax
}

func (c *txConn) Run(ctx context.Context, statement string, limit int) (StatementResult, error) {
	res, err := c.fakeConn.Run(ctx, statement, limit)
	if err == nil {
		switch TransactionEffect(c.syntax, statement) {
		case TxBegins:
			c.inTx = true
		case TxEnds:
			c.inTx = false
		}
	}
	return res, err
}

func (c *txConn) InTransaction() bool { return c.inTx }

func TestQueryStreamReportsOpenTransactions(t *testing.T) {
	conn := &txConn{}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax}, conn)
	if frame := send(t, in, out, QueryRequest{Query: "BEGIN; SELECT 1", RequestID: "a"}); frame["inTransaction"] != true {
		t.Fatalf("after BEGIN: %#v", frame)
	}
	if frame := send(t, in, out, QueryRequest{Query: "SELECT boom", RequestID: "b"}); frame["inTransaction"] != true || frame["error"] == nil {
		t.Fatalf("error inside a transaction: %#v", frame)
	}
	if frame := send(t, in, out, QueryRequest{Query: "ROLLBACK", RequestID: "c"}); frame["inTransaction"] != nil {
		t.Fatalf("after ROLLBACK: %#v", frame)
	}
}

// ownedConn fails the test when Close runs while a statement is running:
// database connections are not safe for concurrent use.
type ownedConn struct {
	fakeConn
	running    atomic.Bool
	concurrent atomic.Bool
	started    chan struct{}
}

func (c *ownedConn) Run(ctx context.Context, _ string, _ int) (StatementResult, error) {
	c.running.Store(true)
	defer c.running.Store(false)
	close(c.started)
	<-ctx.Done()
	time.Sleep(20 * time.Millisecond)
	return StatementResult{}, ctx.Err()
}

func (c *ownedConn) Close() error {
	if c.running.Load() {
		c.concurrent.Store(true)
	}
	return c.fakeConn.Close()
}

func TestSessionCloseNeverClosesAConnectionMidStatement(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		reg := NewRequestRegistry()
		conn := &ownedConn{started: make(chan struct{})}
		in, _, _, done := serveConn(t, QueryStream{Syntax: PostgresSyntax, ReadOnly: readOnly, Requests: reg, Timeout: time.Minute}, conn)
		raw, _ := json.Marshal(QueryRequest{Query: "SELECT pg_sleep(3)", RequestID: "a"})
		go func() { _, _ = in.Write(append(raw, '\n')) }()
		<-conn.started
		reg.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("read-only=%v: stream kept running after the session closed", readOnly)
		}
		if conn.concurrent.Load() {
			t.Fatalf("read-only=%v: the connection was closed while a statement was running on it", readOnly)
		}
		if !conn.isClosed() {
			t.Fatalf("read-only=%v: the connection outlived the session", readOnly)
		}
	}
}

// stalledClient never accepts a write until it is closed, like a peer that
// stopped reading.
type stalledClient struct {
	*io.PipeReader
	ctx    context.Context
	cancel func()
	once   sync.Once
	closed chan struct{}
	wrote  chan struct{}
	// passed is how many frames go through before the client stalls.
	passed int
}

func (c *stalledClient) Write(p []byte) (int, error) {
	if c.passed > 0 {
		c.passed--
		return len(p), nil
	}
	select {
	case c.wrote <- struct{}{}:
	default:
	}
	<-c.closed
	return 0, errors.New("closed")
}

func (c *stalledClient) Close() error {
	c.once.Do(func() { close(c.closed); c.cancel(); _ = c.PipeReader.Close() })
	return nil
}

func (c *stalledClient) Context() context.Context { return c.ctx }

func TestSessionCloseEndsAStreamBlockedOnAStalledClient(t *testing.T) {
	reg := NewRequestRegistry()
	conn := &fakeConn{}
	r, w := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &stalledClient{PipeReader: r, ctx: ctx, cancel: cancel, closed: make(chan struct{}), wrote: make(chan struct{}, 1), passed: 1}
	q := QueryStream{Syntax: PostgresSyntax, Requests: reg, Timeout: time.Minute}
	q.Open = func(context.Context) (QueryConn, error) { return conn, nil }
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	done := make(chan struct{})
	go func() { _ = q.Serve(rc, client); close(done) }()
	raw, _ := json.Marshal(QueryRequest{Query: "SELECT 1", RequestID: "a"})
	go func() { _, _ = w.Write(append(raw, '\n')) }()
	<-client.wrote
	reg.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = client.Close()
		<-done
		t.Fatal("the stream stayed blocked on a stalled client after the session closed")
	}
	if !conn.isClosed() {
		t.Fatal("pinned connection outlived the session")
	}
}

func TestQueryStreamAnswersAMalformedRequestAndKeepsServing(t *testing.T) {
	_, in, out, _ := serveFake(t, QueryStream{Syntax: PostgresSyntax})
	if _, err := in.Write([]byte(`{"query": 5}` + "\n")); err != nil {
		t.Fatal(err)
	}
	if !out.Scan() {
		t.Fatal("no response frame")
	}
	if !strings.Contains(out.Text(), "Invalid query request") {
		t.Fatalf("frame = %s", out.Text())
	}
	if frame := send(t, in, out, QueryRequest{Query: "SELECT 1", RequestID: "b"}); frame["error"] != nil {
		t.Fatalf("stream did not keep serving: %#v", frame)
	}
}

// drainingConn reads past the row limit the way a writable connection does:
// it keeps the first rows, reports the drain, and on "slow" never finishes.
type drainingConn struct{ fakeConn }

func (c *drainingConn) Run(ctx context.Context, statement string, limit int) (StatementResult, error) {
	kept := StatementResult{Statement: statement, Columns: []string{"password", "n"}, Rows: [][]any{{"secret", 1}, {"secret", 2}}, Truncated: true, RowLimit: limit}
	drain := StartDrain(ctx, kept)
	for range 1000 {
		drain.Row()
	}
	if strings.Contains(statement, "slow") {
		<-ctx.Done()
		return kept, ctx.Err()
	}
	kept.RowCount = 2
	return kept, nil
}

func readFrame(t *testing.T, out *bufio.Scanner) map[string]any {
	t.Helper()
	if !out.Scan() {
		t.Fatal("no frame")
	}
	var frame map[string]any
	if err := json.Unmarshal(out.Bytes(), &frame); err != nil {
		t.Fatal(err)
	}
	return frame
}

func TestQueryStreamShowsKeptRowsWhileDrainingPastTheLimit(t *testing.T) {
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 2, MaskedColumns: plugin.DefaultColumnMask()}, &drainingConn{})
	raw, _ := json.Marshal(QueryRequest{Query: "SELECT * FROM big", RequestID: "a"})
	if _, err := in.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
	progress := readFrame(t, out)
	statements, _ := progress["statements"].([]any)
	if progress["progress"] != true || progress["requestId"] != "a" || len(statements) != 1 {
		t.Fatalf("progress frame = %#v", progress)
	}
	kept := statements[0].(map[string]any)
	rows := kept["rows"].([]any)
	if len(rows) != 2 || rows[0].([]any)[0] != plugin.RedactedValue || progress["rowsRead"] != float64(2) {
		t.Fatalf("kept rows = %#v, rowsRead = %v", rows, progress["rowsRead"])
	}
	for {
		frame := readFrame(t, out)
		if frame["progress"] == true {
			continue
		}
		if frame["error"] != nil || frame["truncated"] != true {
			t.Fatalf("final frame = %#v", frame)
		}
		break
	}
}

func TestQueryStreamKeepsTheFirstRowsWhenADrainTimesOut(t *testing.T) {
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax, RowLimit: 2, Timeout: 100 * time.Millisecond}, &drainingConn{})
	raw, _ := json.Marshal(QueryRequest{Query: "SELECT * FROM slow", RequestID: "a"})
	if _, err := in.Write(append(raw, '\n')); err != nil {
		t.Fatal(err)
	}
	frame := readFrame(t, out)
	for frame["progress"] == true {
		frame = readFrame(t, out)
	}
	msg := fmt.Sprint(frame["error"])
	if !strings.Contains(msg, "timed out") || !strings.Contains(msg, "did not complete") || !strings.Contains(msg, "first 2 rows") {
		t.Fatalf("error = %q", msg)
	}
	statements, _ := frame["statements"].([]any)
	if len(statements) != 1 || len(statements[0].(map[string]any)["rows"].([]any)) != 2 {
		t.Fatalf("statements = %#v", frame["statements"])
	}
}

func TestManualCommitOpensATransactionOnceAndReportsIt(t *testing.T) {
	conn := &txConn{}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: PostgresSyntax, Transactions: true}, conn)
	first := send(t, in, out, QueryRequest{Query: "UPDATE t SET a = 1", RequestID: "a", ManualCommit: true})
	if first["inTransaction"] != true {
		t.Fatalf("manual-commit run left no transaction open: %v", first)
	}
	send(t, in, out, QueryRequest{Query: "UPDATE t SET a = 2", RequestID: "b", ManualCommit: true})
	done := send(t, in, out, QueryRequest{Query: "COMMIT", RequestID: "c", ManualCommit: true})
	if done["inTransaction"] == true {
		t.Fatalf("COMMIT left the transaction open: %v", done)
	}
	conn.mu.Lock()
	defer conn.mu.Unlock()
	want := []string{"BEGIN", "UPDATE t SET a = 1", "UPDATE t SET a = 2", "COMMIT"}
	if strings.Join(conn.ran, "|") != strings.Join(want, "|") {
		t.Fatalf("ran %q, want %q", conn.ran, want)
	}
}

func TestManualCommitIsOffInReadOnlyModeAndForPlans(t *testing.T) {
	conn := &txConn{}
	q := QueryStream{Syntax: PostgresSyntax, Transactions: true, ReadOnly: true}
	if q.opensTransaction(conn, QueryRequest{ManualCommit: true}, []string{"SELECT 1"}) {
		t.Fatal("read-only stream opened a transaction")
	}
	q.ReadOnly = false
	if q.opensTransaction(conn, QueryRequest{ManualCommit: true, Explain: ExplainPlan}, []string{"SELECT 1"}) {
		t.Fatal("a plan request opened a transaction")
	}
	if q.opensTransaction(conn, QueryRequest{ManualCommit: true}, []string{"BEGIN"}) {
		t.Fatal("a request that begins its own transaction got another")
	}
	if q.opensTransaction(&fakeConn{}, QueryRequest{ManualCommit: true}, []string{"SELECT 1"}) {
		t.Fatal("a connection without transaction state opened one")
	}
}

func TestStreamInfoIsTheFirstFrame(t *testing.T) {
	client, in, out := newPipeClient(t)
	q := QueryStream{Syntax: PostgresSyntax, Transactions: true, ReadOnly: true, RowLimit: 500}
	rc := plugin.NewRequestContext(context.Background(), plugin.User{}, nil, nil, nil, nil)
	done := make(chan struct{})
	go func() { _ = q.Serve(rc, client); close(done) }()
	t.Cleanup(func() { _ = in.Close(); <-done })
	info, _ := readFrame(t, out)["info"].(map[string]any)
	if info["readOnly"] != true || info["transactions"] != false || info["rowLimit"] != float64(500) {
		t.Fatalf("info = %v", info)
	}
}

func TestManualCommitWarnsWhenDDLCommitsTheOpenTransaction(t *testing.T) {
	conn := &txConn{syntax: MySQLSyntax}
	in, out, _, _ := serveConn(t, QueryStream{Syntax: MySQLSyntax, Transactions: true}, conn)
	first := send(t, in, out, QueryRequest{Query: "UPDATE t SET a = 1", RequestID: "a", ManualCommit: true})
	if first["inTransaction"] != true || first["notice"] != nil {
		t.Fatalf("first run: %v", first)
	}
	ddl := send(t, in, out, QueryRequest{Query: "CREATE TABLE u (a int)", RequestID: "b", ManualCommit: true})
	if ddl["inTransaction"] == true || !strings.Contains(fmt.Sprint(ddl["notice"]), "CREATE committed the open transaction") {
		t.Fatalf("DDL run: %v", ddl)
	}
	again := send(t, in, out, QueryRequest{Query: "CREATE TABLE v (a int)", RequestID: "c", ManualCommit: true})
	if again["notice"] != nil {
		t.Fatalf("DDL without an open transaction warned: %v", again)
	}
}

func TestImplicitCommitNotice(t *testing.T) {
	cases := []struct {
		syntax     Syntax
		statements []string
		want       bool
	}{
		{MySQLSyntax, []string{"INSERT INTO t VALUES (1)", "ALTER TABLE t ADD b int"}, true},
		{MySQLSyntax, []string{"CREATE TEMPORARY TABLE t (a int)"}, false},
		{MySQLSyntax, []string{"COMMIT", "CREATE TABLE t (a int)"}, false},
		{MySQLSyntax, []string{"SELECT 1"}, false},
		{PostgresSyntax, []string{"CREATE TABLE t (a int)"}, false},
		{MySQLSyntax, []string{"SET PASSWORD = 'p'"}, true},
		{MySQLSyntax, []string{"START TRANSACTION"}, true},
		{MySQLSyntax, []string{"RESET PERSIST"}, false},
		{PostgresSyntax, []string{"BEGIN"}, false},
	}
	for _, c := range cases {
		if got := implicitCommitNotice(c.syntax, c.statements) != ""; got != c.want {
			t.Errorf("%d %q: notice %v, want %v", c.syntax, c.statements, got, c.want)
		}
	}
}
