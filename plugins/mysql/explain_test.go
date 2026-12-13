package mysql

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"

	"github.com/charlesng35/shellcn/plugins/shared/sqldb"
	"github.com/charlesng35/shellcn/sdk/plugin"
)

func TestParseTreeBuildsTheAnalyzedPlan(t *testing.T) {
	raw := "-> Nested loop inner join  (cost=2.05 rows=3) (actual time=0.0412..0.0596 rows=3 loops=1)\n" +
		"    -> Filter: (c.id > 1)  (cost=0.55 rows=1) (actual time=0.02..0.03 rows=2 loops=1)\n" +
		"        -> Table scan on c  (cost=0.55 rows=3) (actual time=0.0198..0.0254 rows=3 loops=1)\n" +
		"    -> Index lookup on o using fk (customer_id=c.id)  (cost=0.3 rows=1) (actual time=0.005..0.006 rows=1 loops=3)\n"
	plan, err := explainer{}.Parse(sqldb.StatementResult{Rows: [][]any{{raw}}}, sqldb.ExplainAnalyze)
	if err != nil {
		t.Fatal(err)
	}
	root := plan.Nodes[0]
	if root.Title != "Nested loop inner join" || len(root.Children) != 2 || root.Values["cost"] != 2.05 {
		t.Fatalf("root = %#v", root)
	}
	filter := root.Children[0]
	if filter.Title != "Filter" || filter.Detail[0] != "(c.id > 1)" || len(filter.Children) != 1 || filter.Children[0].Title != "Table scan on c" {
		t.Fatalf("filter = %#v", filter)
	}
	lookup := root.Children[1]
	if lookup.Values["loops"] != 3.0 || lookup.Values["time"] != 0.018 || lookup.Values["actualRows"] != 1.0 {
		t.Fatalf("lookup = %#v", lookup.Values)
	}
	if !plan.Analyze || plan.Columns[0].Key != "time" {
		t.Fatalf("plan columns = %#v", plan.Columns)
	}
}

func TestLocateErrorFindsTheNearText(t *testing.T) {
	stmt := "SELECT *\nFROM t\nWHER id = 1"
	err := fmt.Errorf("%w: %w", plugin.ErrUnavailable, &mysqldriver.MySQLError{Number: 1064, Message: "You have an error in your SQL syntax; check the manual that corresponds to your MySQL server version for the right syntax to use near 'id = 1' at line 3"})
	loc, ok := locateError(err, stmt)
	if !ok || stmt[loc.Offset:] != "id = 1" {
		t.Fatalf("loc = %#v ok=%v", loc, ok)
	}
	err = &mysqldriver.MySQLError{Number: 1064, Message: "syntax to use near '' at line 2"}
	loc, ok = locateError(err, stmt)
	if !ok || !loc.LineOnly || loc.Line != 1 {
		t.Fatalf("loc = %#v", loc)
	}
	if _, ok := locateError(errors.New("other"), stmt); ok {
		t.Fatal("located a non-MySQL error")
	}
}

func TestExplainStatements(t *testing.T) {
	got, _ := explainer{}.Statement("SELECT 1", sqldb.ExplainPlan)
	if !strings.HasPrefix(got, "EXPLAIN FORMAT=TREE ") {
		t.Fatalf("plan statement = %q", got)
	}
}
