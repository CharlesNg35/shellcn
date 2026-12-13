package postgresql

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

const analyzedPlan = `[{"Plan": {"Node Type": "Hash Join", "Join Type": "Left", "Total Cost": 35.5, "Plan Rows": 10, "Plan Width": 64,
 "Actual Total Time": 0.25, "Actual Rows": 3, "Actual Loops": 1, "Hash Cond": "(o.customer_id = c.id)",
 "Plans": [{"Node Type": "Seq Scan", "Relation Name": "orders", "Schema": "public", "Alias": "o", "Total Cost": 20.1,
   "Plan Rows": 1010, "Plan Width": 16, "Actual Total Time": 0.01, "Actual Rows": 3, "Actual Loops": 2,
   "Filter": "(total > 0)", "Rows Removed by Filter": 4}]},
 "Planning Time": 0.123, "Execution Time": 0.456}]`

func TestParsePlanBuildsANodeTree(t *testing.T) {
	plan, err := explainer{}.Parse(sqldb.StatementResult{Rows: [][]any{{analyzedPlan}}}, sqldb.ExplainAnalyze)
	if err != nil {
		t.Fatal(err)
	}
	root := plan.Nodes[0]
	if root.Title != "Hash Join (Left)" || root.Detail[0] != "Hash Cond: (o.customer_id = c.id)" || len(root.Children) != 1 {
		t.Fatalf("root = %#v", root)
	}
	scan := root.Children[0]
	if scan.Detail[0] != "on public.orders o" || scan.Values["time"] != 0.02 || scan.Values["loops"] != 2.0 {
		t.Fatalf("scan = %#v", scan)
	}
	if len(plan.Summary) != 2 || plan.Summary[1].Value != "0.456 ms" || plan.Columns[0].Key != "time" {
		t.Fatalf("summary = %#v columns=%#v", plan.Summary, plan.Columns)
	}
}

func TestLocateErrorUsesTheCharacterPosition(t *testing.T) {
	stmt := "SELECT 'é' FROM nope"
	err := fmt.Errorf("%w: %w", plugin.ErrUnavailable, &pgconn.PgError{Message: "relation does not exist", Position: 17})
	loc, ok := locateError(err, stmt)
	if !ok || stmt[loc.Offset:] != "nope" {
		t.Fatalf("loc = %#v ok=%v", loc, ok)
	}
}
