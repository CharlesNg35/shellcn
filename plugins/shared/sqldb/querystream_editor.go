package sqldb

import (
	"errors"
	"fmt"
	"strings"

	"github.com/charlesng35/shellcn/sdk/plugin"
)

// selectStatements splits the request query and keeps what the request asks
// to run: every statement, or only the one under the cursor.
func (q QueryStream) selectStatements(req QueryRequest) ([]StatementSpan, error) {
	spans := SplitStatementSpans(q.Syntax, req.Query)
	if req.Explain != "" && req.Explain != ExplainPlan && req.Explain != ExplainAnalyze {
		return nil, fmt.Errorf("%w: unknown explain mode %q", plugin.ErrInvalidInput, req.Explain)
	}
	if req.Explain != "" && q.Explainer == nil {
		return nil, fmt.Errorf("%w: this database has no query plan view", plugin.ErrNotSupported)
	}
	if req.Cursor != nil && len(spans) > 1 {
		i := StatementAt(req.Query, spans, byteOffset(req.Query, *req.Cursor))
		spans = spans[i : i+1]
	}
	if req.Explain != "" && len(spans) > 1 {
		return nil, fmt.Errorf("%w: a plan covers one statement; put the cursor in it or select it", plugin.ErrInvalidInput)
	}
	return spans, nil
}

// analyzeConfirmMessage replaces the usual confirmation text: an EXPLAIN
// ANALYZE looks like a read but really runs the statement.
const analyzeConfirmMessage = "EXPLAIN ANALYZE executes the statement, so its changes are applied. Run it?"

func (q QueryStream) explainStatements(statements []string, mode ExplainMode) ([]string, error) {
	out := make([]string, len(statements))
	for i, st := range statements {
		explained, err := q.Explainer.Statement(st, mode)
		if err != nil {
			return nil, err
		}
		out[i] = explained
	}
	return out, nil
}

// explainResult turns the explain statement's rows into a plan.
func (q QueryStream) explainResult(result QueryResult, mode ExplainMode) (QueryResult, error) {
	if len(result.Statements) == 0 {
		return result, fmt.Errorf("%w: the server returned no plan", plugin.ErrUnavailable)
	}
	plan, err := q.Explainer.Parse(result.Statements[0], mode)
	if err != nil {
		return result, err
	}
	out := QueryResult{
		RequestID:  result.RequestID,
		Columns:    []string{},
		Rows:       [][]any{},
		ElapsedMS:  result.ElapsedMS,
		Statement:  result.Statement,
		CommandTag: "EXPLAIN",
		Plan:       plan,
		Statements: []StatementResult{{Columns: []string{}, Rows: [][]any{}, ElapsedMS: result.ElapsedMS, Statement: result.Statement, CommandTag: "EXPLAIN"}},
	}
	return out, nil
}

// placeStatements records where each statement sits in the request query.
func placeStatements(results []StatementResult, script string, spans []StatementSpan) {
	for i := range results {
		if i < len(spans) {
			r := unitRange(script, spans[i].Start, spans[i].End)
			results[i].Range = &r
		}
	}
}

// locateError points the error frame at the failed statement and, when the
// driver says where, at the failing part of it.
func (q QueryStream) locateError(frame *QueryErrorFrame, script string, spans []StatementSpan, run []string, err error) {
	placeStatements(frame.Statements, script, spans)
	var qe *queryError
	if !errors.As(err, &qe) || qe.index < 0 || qe.index >= len(spans) {
		return
	}
	span := spans[qe.index]
	r := unitRange(script, span.Start, span.End)
	frame.StatementRange = &r
	if q.Locate == nil {
		return
	}
	sent := span.Text
	if qe.index < len(run) {
		sent = run[qe.index]
	}
	loc, ok := q.Locate(qe.err, sent)
	if !ok {
		return
	}
	// An explain statement wraps the user's statement in a prefix.
	if prefix := len(sent) - len(span.Text); prefix > 0 && strings.HasSuffix(sent, span.Text) && !loc.LineOnly {
		if loc.Offset < prefix {
			return
		}
		loc.Offset -= prefix
	}
	er := errorRange(q.Syntax, script, span, loc)
	frame.ErrorRange = &er
}
