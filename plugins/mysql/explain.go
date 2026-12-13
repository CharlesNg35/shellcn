package mysql

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

var nearLine = regexp.MustCompile(`(?s)near '(.*)' at line (\d+)$`)

// locateError reads MySQL's "near '…' at line N" from a parse error. The
// quoted text is where parsing stopped; an empty one means the statement
// ended too early, so only the line is marked.
func locateError(err error, statement string) (sqldb.ErrorLocation, bool) {
	var me *mysqldriver.MySQLError
	if !errors.As(err, &me) {
		return sqldb.ErrorLocation{}, false
	}
	m := nearLine.FindStringSubmatch(me.Message)
	if m == nil {
		return sqldb.ErrorLocation{}, false
	}
	line, err := strconv.Atoi(m[2])
	if err != nil || line < 1 {
		return sqldb.ErrorLocation{}, false
	}
	start := 0
	for i := 1; i < line; i++ {
		next := strings.IndexByte(statement[start:], '\n')
		if next < 0 {
			break
		}
		start += next + 1
	}
	if near := m[1]; near != "" {
		// MySQL cuts the quoted text at 80 characters.
		probe := near
		if len(probe) > 40 {
			probe = probe[:40]
		}
		if i := strings.Index(statement[start:], probe); i >= 0 {
			return sqldb.ErrorLocation{Offset: start + i}, true
		}
	}
	return sqldb.ErrorLocation{Line: line - 1, LineOnly: true}, true
}

// explainer uses the TREE format: EXPLAIN ANALYZE only speaks it, so the plan
// and the measured plan read the same way.
type explainer struct{}

func (explainer) Statement(statement string, mode sqldb.ExplainMode) (string, error) {
	if mode == sqldb.ExplainAnalyze {
		return "EXPLAIN ANALYZE " + statement, nil
	}
	return "EXPLAIN FORMAT=TREE " + statement, nil
}

var (
	planColumns = []sqldb.PlanColumn{
		{Key: "cost", Label: "Cost", Numeric: true},
		{Key: "rows", Label: "Rows", Numeric: true},
	}
	analyzeColumns = []sqldb.PlanColumn{
		{Key: "time", Label: "Time (ms)", Numeric: true},
		{Key: "actualRows", Label: "Rows", Numeric: true},
		{Key: "rows", Label: "Estimated", Numeric: true},
		{Key: "loops", Label: "Loops", Numeric: true},
		{Key: "cost", Label: "Cost", Numeric: true},
	}
	costPattern   = regexp.MustCompile(`\(cost=([0-9.e+]+)(?:\.\.[0-9.e+]+)? rows=([0-9.e+]+)\)`)
	actualPattern = regexp.MustCompile(`\(actual time=[0-9.e+]+\.\.([0-9.e+]+) rows=([0-9.e+]+) loops=([0-9]+)\)`)
)

func (explainer) Parse(result sqldb.StatementResult, mode sqldb.ExplainMode) (*sqldb.Plan, error) {
	if len(result.Rows) == 0 || len(result.Rows[0]) == 0 {
		return nil, fmt.Errorf("%w: MySQL returned no plan", plugin.ErrUnavailable)
	}
	raw := fmt.Sprint(result.Rows[0][0])
	nodes := parseTree(raw)
	if len(nodes) == 0 {
		return nil, fmt.Errorf("%w: MySQL returned a plan in an unexpected format", plugin.ErrUnavailable)
	}
	plan := &sqldb.Plan{Analyze: mode == sqldb.ExplainAnalyze, Columns: planColumns, Nodes: nodes, Raw: raw}
	if plan.Analyze {
		plan.Columns = analyzeColumns
	}
	return plan, nil
}

type treeFrame struct {
	indent int
	node   *sqldb.PlanNode
}

// parseTree reads MySQL's indented "-> operation  (cost=… rows=…)" lines.
func parseTree(raw string) []sqldb.PlanNode {
	var roots []sqldb.PlanNode
	var stack []treeFrame
	var last *sqldb.PlanNode
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "" {
			continue
		}
		indent := len(line) - len(trimmed)
		if !strings.HasPrefix(trimmed, "-> ") {
			if last != nil {
				last.Detail = append(last.Detail, strings.TrimSpace(trimmed))
			}
			continue
		}
		node := treeNode(strings.TrimPrefix(trimmed, "-> "))
		for len(stack) > 0 && stack[len(stack)-1].indent >= indent {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, node)
			last = &roots[len(roots)-1]
		} else {
			parent := stack[len(stack)-1].node
			parent.Children = append(parent.Children, node)
			last = &parent.Children[len(parent.Children)-1]
		}
		stack = append(stack, treeFrame{indent: indent, node: last})
	}
	return roots
}

func treeNode(text string) sqldb.PlanNode {
	node := sqldb.PlanNode{Values: map[string]any{}}
	if m := costPattern.FindStringSubmatch(text); m != nil {
		setFloat(node.Values, "cost", m[1])
		setFloat(node.Values, "rows", m[2])
	}
	if m := actualPattern.FindStringSubmatch(text); m != nil {
		setFloat(node.Values, "actualRows", m[2])
		setFloat(node.Values, "loops", m[3])
		if t, err := strconv.ParseFloat(m[1], 64); err == nil {
			loops, _ := strconv.ParseFloat(m[3], 64)
			node.Values["time"] = float64(int64(t*max(loops, 1)*1000+0.5)) / 1000
		}
	}
	title := text
	if i := strings.Index(title, "  ("); i >= 0 {
		title = title[:i]
	} else if i := strings.Index(title, " (cost="); i >= 0 {
		title = title[:i]
	} else if i := strings.Index(title, " (actual"); i >= 0 {
		title = title[:i]
	}
	title = strings.TrimSpace(title)
	if head, detail, ok := strings.Cut(title, ": "); ok && !strings.Contains(head, " on ") {
		node.Title = head
		node.Detail = []string{detail}
	} else {
		node.Title = title
	}
	return node
}

func setFloat(values map[string]any, key, raw string) {
	if f, err := strconv.ParseFloat(raw, 64); err == nil {
		values[key] = f
	}
}
