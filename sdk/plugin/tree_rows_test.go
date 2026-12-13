package plugin

import (
	"fmt"
	"testing"
)

func procRows() []map[string]any {
	return []map[string]any{
		{"pid": 1, "ppid": 0, "name": "init", "cpu": 1.0},
		{"pid": 2, "ppid": 0, "name": "kthreadd", "cpu": 0.0},
		{"pid": 10, "ppid": 1, "name": "sshd", "cpu": 0.5},
		{"pid": 11, "ppid": 1, "name": "cron", "cpu": 2.0},
		{"pid": 12, "ppid": 10, "name": "bash", "cpu": 0.1},
		{"pid": 50, "ppid": 999, "name": "orphan", "cpu": 3.0},
		{"pid": 60, "ppid": 60, "name": "self", "cpu": 0.0},
	}
}

var procTree = TableTree{IDKey: "pid", HasChildrenKey: "hasChildren"}

func TestTreeRowsRootsIncludeOrphansAndMarkParents(t *testing.T) {
	page, err := TreeRows(queryRC("/x?sort=pid"), procRows(), procTree, "ppid")
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(names(page.Items)); got != "[init kthreadd orphan self]" {
		t.Fatalf("roots = %s", got)
	}
	want := map[string]bool{"init": true, "kthreadd": false, "orphan": false, "self": false}
	for _, r := range page.Items {
		if r["hasChildren"] != want[r["name"].(string)] {
			t.Fatalf("%v hasChildren = %v", r["name"], r["hasChildren"])
		}
	}
	if _, ok := procRows()[0]["hasChildren"]; ok {
		t.Fatal("source rows must not be modified")
	}
}

func TestTreeRowsChildrenSortedAndPaged(t *testing.T) {
	page, err := TreeRows(queryRC("/x?p.parent=1&limit=1"), procRows(), procTree, "ppid", SortKey{Field: "cpu", Desc: true})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(names(page.Items)) != "[cron]" || page.NextCursor != "1" || *page.Total != 2 {
		t.Fatalf("page = %+v", page)
	}
	page, _ = TreeRows(queryRC("/x?p.parent=1&limit=1&cursor=1"), procRows(), procTree, "ppid", SortKey{Field: "cpu", Desc: true})
	if fmt.Sprint(names(page.Items)) != "[sshd]" || page.Items[0]["hasChildren"] != true {
		t.Fatalf("second page = %+v", page.Items)
	}
	page, _ = TreeRows(queryRC("/x?p.parent=60"), procRows(), procTree, "ppid")
	if len(page.Items) != 0 {
		t.Fatalf("a self-parented row is not its own child: %+v", page.Items)
	}
}

func TestTreeRowsFlatWhenFilteredOrSwitchedOff(t *testing.T) {
	page, _ := TreeRows(queryRC("/x?filter=bash"), procRows(), procTree, "ppid")
	if fmt.Sprint(names(page.Items)) != "[bash]" {
		t.Fatalf("search must match at any depth: %v", names(page.Items))
	}
	page, _ = TreeRows(queryRC("/x?where.cpu=gt:1"), procRows(), procTree, "ppid")
	if len(page.Items) != 2 {
		t.Fatalf("column filter must be flat: %v", names(page.Items))
	}
	optional := procTree
	optional.WhenParam = "tree"
	page, _ = TreeRows(queryRC("/x"), procRows(), optional, "ppid")
	if len(page.Items) != len(procRows()) {
		t.Fatalf("tree off must list every row: %v", names(page.Items))
	}
	page, _ = TreeRows(queryRC("/x?p.tree=1"), procRows(), optional, "ppid")
	if len(page.Items) != 4 {
		t.Fatalf("tree on must list roots: %v", names(page.Items))
	}
}

func TestTableTreeParentDefault(t *testing.T) {
	if (TableTree{}).Parent() != DefaultTreeParentParam || (TableTree{ParentParam: "of"}).Parent() != "of" {
		t.Fatal("parent param")
	}
}
