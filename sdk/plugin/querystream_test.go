package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// scriptStream feeds fixed input frames and records what the server writes.
type scriptStream struct {
	in  io.Reader
	out bytes.Buffer
}

func (s *scriptStream) Read(p []byte) (int, error)  { return s.in.Read(p) }
func (s *scriptStream) Write(p []byte) (int, error) { return s.out.Write(p) }
func (*scriptStream) Close() error                  { return nil }
func (*scriptStream) Context() context.Context      { return context.Background() }

type consoleRequest struct {
	RequestID string `json:"requestId"`
	Query     string `json:"query"`
	Confirm   bool   `json:"confirm"`
}

type auditEntry struct {
	result AuditResult
	params map[string]string
}

func runQueryStream(t *testing.T, stream QueryStream[consoleRequest], input string) ([]map[string]any, []auditEntry) {
	t.Helper()
	var audits []auditEntry
	rc := NewRequestContext(context.Background(), User{}, nil, nil, nil, nil).
		WithAuditHook(func(_ context.Context, result AuditResult, params map[string]string, _ error) {
			audits = append(audits, auditEntry{result, params})
		})
	client := &scriptStream{in: strings.NewReader(input)}
	if err := stream.Serve(rc, client); err != nil {
		t.Fatalf("Serve = %v", err)
	}
	var frames []map[string]any
	dec := json.NewDecoder(&client.out)
	for dec.More() {
		var f map[string]any
		if err := dec.Decode(&f); err != nil {
			t.Fatal(err)
		}
		frames = append(frames, f)
	}
	return frames, audits
}

func consoleStream(readOnly bool) QueryStream[consoleRequest] {
	writes := func(q string) bool { return strings.HasPrefix(q, "set") || strings.HasPrefix(q, "drop") }
	return QueryStream[consoleRequest]{
		Policy: QueryPolicy{
			ReadOnly: readOnly, RequireConfirm: true, ConfirmMessage: "Review it first.",
			Writes: writes, NeedsReview: func(q string) bool { return strings.HasPrefix(q, "drop") },
		},
		Query: func(r consoleRequest) (string, bool) { return r.Query, r.Confirm },
		Run: func(_ context.Context, r consoleRequest) (any, error) {
			if r.Query == "boom" {
				return nil, fmt.Errorf("%w: server went away", ErrUnavailable)
			}
			return map[string]any{"requestId": r.RequestID, "ran": r.Query}, nil
		},
	}
}

func TestQueryStreamAppliesThePolicyAndAuditsEveryRequest(t *testing.T) {
	input := `{"requestId":"1","query":"get a"}
{"requestId":"2","query":"drop t"}
{"requestId":"3","query":"drop t","confirm":true}
{"requestId":"4","query":"boom"}
`
	frames, audits := runQueryStream(t, consoleStream(false), input)
	if len(frames) != 4 || len(audits) != 4 {
		t.Fatalf("frames %v audits %v", frames, audits)
	}
	if frames[0]["ran"] != "get a" || frames[2]["ran"] != "drop t" {
		t.Errorf("allowed queries did not run: %v", frames)
	}
	if frames[1]["requiresConfirmation"] != true || frames[1]["confirmMessage"] != "Review it first." || frames[1]["requestId"] != "2" || frames[1]["error"] != ErrNeedsConfirmation.Error() {
		t.Errorf("unconfirmed drop = %v", frames[1])
	}
	if frames[3]["error"] != "server went away" || frames[3]["requestId"] != "4" || frames[3]["requiresConfirmation"] != nil {
		t.Errorf("failed run = %v", frames[3])
	}
	want := []AuditResult{AuditAllowed, AuditDenied, AuditAllowed, AuditError}
	for i, a := range audits {
		if a.result != want[i] {
			t.Errorf("audit %d = %s, want %s", i, a.result, want[i])
		}
	}
	if audits[1].params["query"] != "drop t" {
		t.Errorf("default audit params = %v", audits[1].params)
	}
}

func TestQueryStreamBlocksWritesWhenReadOnly(t *testing.T) {
	frames, audits := runQueryStream(t, consoleStream(true), `{"query":"set a 1","confirm":true}`)
	if len(frames) != 1 || frames[0]["error"] != "read-only mode blocks write operations" || frames[0]["requestId"] != nil {
		t.Fatalf("frames = %v", frames)
	}
	if audits[0].result != AuditDenied {
		t.Errorf("a blocked write is audited as %s", audits[0].result)
	}
}

func TestQueryStreamStopsAtAFrameItCannotDecode(t *testing.T) {
	input := `{"requestId":"1","query":7}
{"requestId":"2","query":"get a"}
{not json
{"requestId":"3","query":"get b"}
`
	frames, audits := runQueryStream(t, consoleStream(false), input)
	if len(frames) != 3 {
		t.Fatalf("frames = %v", frames)
	}
	if frames[0]["error"] != InvalidQueryRequest || frames[0]["requestId"] != "1" {
		t.Errorf("wrong-shape frame = %v", frames[0])
	}
	if frames[1]["ran"] != "get a" {
		t.Errorf("the stream must go on after a wrong-shape frame: %v", frames[1])
	}
	if frames[2]["error"] != InvalidQueryRequest {
		t.Errorf("malformed frame = %v", frames[2])
	}
	if len(audits) != 1 {
		t.Errorf("only run requests are audited, got %d", len(audits))
	}
}

func TestQueryStreamHooks(t *testing.T) {
	errAt := errors.New("bad token")
	stream := QueryStream[consoleRequest]{
		Run: func(context.Context, consoleRequest) (any, error) { return nil, fmt.Errorf("%w: at 3", errAt) },
		AuditParams: func(r consoleRequest, _ any, err error) map[string]string {
			return map[string]string{"q": r.Query, "failed": fmt.Sprint(err != nil)}
		},
		ErrorFields: func(consoleRequest, error) map[string]any { return map[string]any{"statementIndex": 0} },
		Denied:      []func(error) bool{ErrorIs(errAt)},
	}
	frames, audits := runQueryStream(t, stream, `{"query":"x"}`)
	if frames[0]["statementIndex"] != float64(0) || audits[0].result != AuditDenied || audits[0].params["failed"] != "true" {
		t.Fatalf("frames %v audits %v", frames, audits)
	}
}

// A console shows the backend's own errors, but an internal one only as its
// status and the ref its audit row carries.
func TestQueryStreamHidesInternalErrorsBehindARef(t *testing.T) {
	errSyntax := errors.New(`syntax error at or near "selec"`)
	stream := QueryStream[consoleRequest]{
		Run: func(_ context.Context, r consoleRequest) (any, error) {
			if r.Query == "selec" {
				return nil, fmt.Errorf("statement 1: %w", errSyntax)
			}
			return nil, errors.New("dial tcp 10.0.4.7:27017: auth failed for admin")
		},
		Query:    func(r consoleRequest) (string, bool) { return r.Query, r.Confirm },
		OwnError: func(err error) bool { return errors.Is(err, errSyntax) },
	}
	frames, audits := runQueryStream(t, stream, `{"query":"selec"}
{"query":"find"}`)
	if frames[0]["error"] != `statement 1: syntax error at or near "selec"` || audits[0].params["ref"] != "" {
		t.Errorf("the database's own error = %v, audit %v", frames[0], audits[0].params)
	}
	ref := audits[1].params["ref"]
	if ref == "" || frames[1]["error"] != "Internal Server Error (ref "+ref+")" || audits[1].params["query"] != "find" {
		t.Errorf("internal error frame = %v, audit %v", frames[1], audits[1].params)
	}
}

// A console with a policy but no Query to judge refuses instead of running
// unchecked.
func TestQueryStreamWithAPolicyNeedsQuery(t *testing.T) {
	for _, policy := range []QueryPolicy{{ReadOnly: true}, {RequireConfirm: true}} {
		ran := false
		stream := QueryStream[consoleRequest]{
			Policy: policy,
			Run:    func(context.Context, consoleRequest) (any, error) { ran = true; return map[string]any{}, nil },
		}
		frames, _ := runQueryStream(t, stream, `{"query":"drop t"}`)
		if ran || !strings.Contains(fmt.Sprint(frames[0]["error"]), "no query to check") {
			t.Errorf("%+v: ran=%v frames=%v", policy, ran, frames)
		}
	}
	ran := false
	open := QueryStream[consoleRequest]{Run: func(context.Context, consoleRequest) (any, error) { ran = true; return map[string]any{}, nil }}
	if runQueryStream(t, open, `{"query":"x"}`); !ran {
		t.Error("a console without a policy must still run")
	}
}

func TestQueryPolicyCheck(t *testing.T) {
	if err := (QueryPolicy{}).Check("anything", false); err != nil {
		t.Errorf("an open policy blocked a query: %v", err)
	}
	if err := (QueryPolicy{ReadOnly: true}).Check("SELECT 1", false); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only without Writes must refuse every query: %v", err)
	}
	if err := (QueryPolicy{RequireConfirm: true}).Check("SELECT 1", false); !errors.Is(err, ErrNeedsConfirmation) {
		t.Errorf("confirm without a classifier must ask for every query: %v", err)
	}
	if err := (QueryPolicy{RequireConfirm: true}).Check("SELECT 1", true); err != nil {
		t.Errorf("a confirmed query was refused: %v", err)
	}
	reads := func(string) bool { return false }
	if err := (QueryPolicy{ReadOnly: true, RequireConfirm: true, Writes: reads}).Check("SELECT 1", false); err != nil {
		t.Errorf("a classified read was refused: %v", err)
	}
	p := QueryPolicy{RequireConfirm: true, Writes: func(string) bool { return true }}
	if err := p.Check("w", false); !errors.Is(err, ErrNeedsConfirmation) {
		t.Errorf("NeedsReview falls back to Writes: %v", err)
	}
}

func TestQueryStreamSendsItsInfoFirst(t *testing.T) {
	stream := consoleStream(true)
	stream.Info = map[string]any{"info": map[string]any{"readOnly": true}}
	frames, _ := runQueryStream(t, stream, `{"requestId":"a","query":"get a"}`)
	if len(frames) != 2 || fmt.Sprint(frames[0]["info"]) != "map[readOnly:true]" || frames[1]["ran"] != "get a" {
		t.Fatalf("frames = %v", frames)
	}
}
