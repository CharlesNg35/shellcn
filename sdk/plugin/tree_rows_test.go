package plugin

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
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

func TestTreeRowsCycleRowsAreRootsOnce(t *testing.T) {
	rows := append(procRows(),
		map[string]any{"pid": 70, "ppid": 71, "name": "a", "cpu": 0.0},
		map[string]any{"pid": 71, "ppid": 70, "name": "b", "cpu": 0.0},
		map[string]any{"pid": 72, "ppid": 70, "name": "c", "cpu": 0.0},
	)
	page, _ := TreeRows(queryRC("/x?sort=pid"), rows, procTree, "ppid")
	if got := fmt.Sprint(names(page.Items)); got != "[init kthreadd orphan self a b]" {
		t.Fatalf("roots = %s", got)
	}
	page, _ = TreeRows(queryRC("/x?p.parent=70"), rows, procTree, "ppid")
	if got := fmt.Sprint(names(page.Items)); got != "[c]" {
		t.Fatalf("children of a = %s, want only c (b is a root)", got)
	}
	page, _ = TreeRows(queryRC("/x?p.parent=71"), rows, procTree, "ppid")
	if len(page.Items) != 0 {
		t.Fatalf("children of b = %v", names(page.Items))
	}
}

func TestTableTreeProjectsItsParentParam(t *testing.T) {
	b, err := json.Marshal(TableTree{IDKey: "pid"})
	if err != nil || !strings.Contains(string(b), `"parentParam":"parent"`) {
		t.Fatalf("json = %s, %v", b, err)
	}
}

// slowTreeRoot walks one id's parent chain; treeRoots must agree with it.
func slowTreeRoot(id string, parentOf map[string]string) bool {
	seen := map[string]bool{id: true}
	for cur := id; ; {
		p, ok := parentOf[cur]
		if !ok || p == "" {
			return cur == id
		}
		if _, known := parentOf[p]; !known {
			return cur == id
		}
		if p == id {
			return true
		}
		if seen[p] {
			return false
		}
		seen[p] = true
		cur = p
	}
}

func TestTreeRootsMatchesAWalkPerID(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for trial := range 300 {
		n := 1 + rng.IntN(30)
		parentOf := make(map[string]string, n)
		for i := range n {
			switch k := rng.IntN(n + 3); k {
			case n:
				parentOf[strconv.Itoa(i)] = ""
			case n + 1:
				parentOf[strconv.Itoa(i)] = "missing"
			default:
				parentOf[strconv.Itoa(i)] = strconv.Itoa(k % n)
			}
		}
		roots := treeRoots(parentOf)
		for id := range parentOf {
			if got, want := roots[id], slowTreeRoot(id, parentOf); got != want {
				t.Fatalf("trial %d: %v: root(%s) = %v, want %v", trial, parentOf, id, got, want)
			}
		}
	}
}

func TestTreeRootsDeepChainIsLinear(t *testing.T) {
	const n = 200_000
	parentOf := make(map[string]string, n)
	parentOf["0"] = ""
	for i := 1; i < n; i++ {
		parentOf[strconv.Itoa(i)] = strconv.Itoa(i - 1)
	}
	roots := treeRoots(parentOf)
	if len(roots) != 1 || !roots["0"] {
		t.Fatalf("roots = %d, want only 0", len(roots))
	}
}
