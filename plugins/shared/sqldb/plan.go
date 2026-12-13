package sqldb

// ExplainMode selects what an explain request shows: the planner's estimate,
// or the plan measured by running the statement.
type ExplainMode string

const (
	ExplainPlan    ExplainMode = "plan"
	ExplainAnalyze ExplainMode = "analyze"
)

// Plan is a query plan in a dialect-neutral shape the editor renders as a
// tree table: Columns name the per-node values shown next to each operation.
type Plan struct {
	Analyze bool         `json:"analyze,omitempty"`
	Columns []PlanColumn `json:"columns"`
	Nodes   []PlanNode   `json:"nodes"`
	Summary []PlanMetric `json:"summary,omitempty"`
	// Raw is the server's own plan output, for copying or a closer look.
	Raw string `json:"raw,omitempty"`
}

type PlanColumn struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	// Numeric columns are right-aligned; the editor also shades the node that
	// holds the column's largest value.
	Numeric bool `json:"numeric,omitempty"`
}

type PlanNode struct {
	Title    string         `json:"title"`
	Detail   []string       `json:"detail,omitempty"`
	Values   map[string]any `json:"values,omitempty"`
	Children []PlanNode     `json:"children,omitempty"`
}

type PlanMetric struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// Explainer turns one statement into its explain statement and reads the plan
// back from that statement's result.
type Explainer interface {
	Statement(statement string, mode ExplainMode) (string, error)
	Parse(result StatementResult, mode ExplainMode) (*Plan, error)
}
