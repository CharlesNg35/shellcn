package postgresql

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

// locateError reads the character position PostgreSQL reports for syntax and
// name errors.
func locateError(err error, statement string) (sqldb.ErrorLocation, bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Position <= 0 {
		return sqldb.ErrorLocation{}, false
	}
	return sqldb.ErrorLocation{Offset: sqldb.RuneOffset(statement, int(pgErr.Position))}, true
}

type explainer struct{}

func (explainer) Statement(statement string, mode sqldb.ExplainMode) (string, error) {
	if mode == sqldb.ExplainAnalyze {
		return "EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) " + statement, nil
	}
	return "EXPLAIN (FORMAT JSON) " + statement, nil
}

var (
	planColumns = []sqldb.PlanColumn{
		{Key: "cost", Label: "Cost", Numeric: true},
		{Key: "rows", Label: "Rows", Numeric: true},
		{Key: "width", Label: "Width", Numeric: true},
	}
	analyzeColumns = []sqldb.PlanColumn{
		{Key: "time", Label: "Time (ms)", Numeric: true},
		{Key: "actualRows", Label: "Rows", Numeric: true},
		{Key: "rows", Label: "Estimated", Numeric: true},
		{Key: "loops", Label: "Loops", Numeric: true},
		{Key: "cost", Label: "Cost", Numeric: true},
	}
)

func (explainer) Parse(result sqldb.StatementResult, mode sqldb.ExplainMode) (*sqldb.Plan, error) {
	raw, err := planText(result)
	if err != nil {
		return nil, err
	}
	var doc []map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil || len(doc) == 0 {
		return nil, fmt.Errorf("%w: PostgreSQL returned a plan in an unexpected format", plugin.ErrUnavailable)
	}
	root, _ := doc[0]["Plan"].(map[string]any)
	if root == nil {
		return nil, fmt.Errorf("%w: PostgreSQL returned no plan", plugin.ErrUnavailable)
	}
	pretty, _ := json.MarshalIndent(doc, "", "  ")
	plan := &sqldb.Plan{
		Analyze: mode == sqldb.ExplainAnalyze,
		Columns: planColumns,
		Nodes:   []sqldb.PlanNode{planNode(root)},
		Raw:     string(pretty),
	}
	if plan.Analyze {
		plan.Columns = analyzeColumns
	}
	for _, key := range []string{"Planning Time", "Execution Time"} {
		if v, ok := doc[0][key].(float64); ok {
			plan.Summary = append(plan.Summary, sqldb.PlanMetric{Label: key, Value: fmt.Sprintf("%.3f ms", v)})
		}
	}
	return plan, nil
}

func planText(result sqldb.StatementResult) (string, error) {
	if len(result.Rows) == 0 || len(result.Rows[0]) == 0 {
		return "", fmt.Errorf("%w: PostgreSQL returned no plan", plugin.ErrUnavailable)
	}
	switch v := result.Rows[0][0].(type) {
	case string:
		return v, nil
	default:
		b, err := json.Marshal(v)
		return string(b), err
	}
}

var planDetailKeys = []string{
	"Index Cond", "Recheck Cond", "Hash Cond", "Merge Cond", "Join Filter", "Filter",
	"One-Time Filter", "Cache Key", "Subplan Name", "CTE Name", "Function Name",
}

func planNode(n map[string]any) sqldb.PlanNode {
	title, _ := n["Node Type"].(string)
	if join, ok := n["Join Type"].(string); ok && join != "" && join != "Inner" {
		title += " (" + join + ")"
	}
	if parallel, _ := n["Parallel Aware"].(bool); parallel {
		title = "Parallel " + title
	}
	node := sqldb.PlanNode{Title: title, Values: map[string]any{}}
	if rel, ok := n["Relation Name"].(string); ok {
		target := rel
		if schema, ok := n["Schema"].(string); ok && schema != "" {
			target = schema + "." + rel
		}
		if alias, ok := n["Alias"].(string); ok && alias != "" && alias != rel {
			target += " " + alias
		}
		node.Detail = append(node.Detail, "on "+target)
	}
	if index, ok := n["Index Name"].(string); ok {
		node.Detail = append(node.Detail, "using "+index)
	}
	for _, key := range planDetailKeys {
		if v, ok := n[key].(string); ok && v != "" {
			node.Detail = append(node.Detail, key+": "+v)
		}
	}
	for _, key := range []string{"Sort Key", "Group Key"} {
		if list, ok := n[key].([]any); ok && len(list) > 0 {
			parts := make([]string, len(list))
			for i, p := range list {
				parts[i] = fmt.Sprint(p)
			}
			node.Detail = append(node.Detail, key+": "+strings.Join(parts, ", "))
		}
	}
	if removed, ok := n["Rows Removed by Filter"].(float64); ok && removed > 0 {
		node.Detail = append(node.Detail, fmt.Sprintf("Rows removed by filter: %.0f", removed))
	}
	setNumber(node.Values, "cost", n["Total Cost"])
	setNumber(node.Values, "rows", n["Plan Rows"])
	setNumber(node.Values, "width", n["Plan Width"])
	setNumber(node.Values, "actualRows", n["Actual Rows"])
	setNumber(node.Values, "loops", n["Actual Loops"])
	if t, ok := n["Actual Total Time"].(float64); ok {
		loops, _ := n["Actual Loops"].(float64)
		if loops < 1 {
			loops = 1
		}
		node.Values["time"] = roundMs(t * loops)
	}
	if children, ok := n["Plans"].([]any); ok {
		for _, c := range children {
			if child, ok := c.(map[string]any); ok {
				node.Children = append(node.Children, planNode(child))
			}
		}
	}
	return node
}

func setNumber(values map[string]any, key string, v any) {
	if f, ok := v.(float64); ok {
		values[key] = f
	}
}

func roundMs(v float64) float64 {
	return float64(int64(v*1000+0.5)) / 1000
}
