package plugin

import "fmt"

// TreeRows serves a TableTree from rows held in memory, where parentKey holds
// each row's parent id. With the tree's parent param set it pages that row's
// children; otherwise the roots: rows whose parent is empty or not among the
// rows (orphans). Each returned row is a copy with HasChildrenKey set. Search,
// column filters, or the tree switched off (WhenParam unset) return the
// matching rows flat, as PageRows does.
func TreeRows[R ~map[string]any](rc *RequestContext, rows []R, tree TableTree, parentKey string, defaultSort ...SortKey) (Page[R], error) {
	req, err := rc.Page()
	if err != nil {
		return Page[R]{}, err
	}
	if !treeActive(rc, req, tree) {
		return SliceRows(QueryRows(rows, req, defaultSort...), req)
	}

	parentOf := make(map[string]string, len(rows))
	for _, r := range rows {
		parentOf[treeKey(r[tree.IDKey])] = treeKey(r[parentKey])
	}
	root := make([]bool, len(rows))
	childCount := make(map[string]int, len(rows))
	for i, r := range rows {
		self := treeKey(r[tree.IDKey])
		root[i] = treeRoot(self, parentOf)
		if !root[i] {
			childCount[parentOf[self]]++
		}
	}

	parent := rc.ParamOrQuery(tree.Parent())
	level := make([]R, 0)
	for i, r := range rows {
		if (parent == "" && root[i]) || (parent != "" && !root[i] && treeKey(r[parentKey]) == parent) {
			level = append(level, r)
		}
	}

	page, err := SliceRows(QueryRows(level, req, defaultSort...), req)
	if err != nil || tree.HasChildrenKey == "" {
		return page, err
	}
	for i, r := range page.Items {
		out := make(R, len(r)+1)
		for k, v := range r {
			out[k] = v
		}
		out[tree.HasChildrenKey] = childCount[treeKey(r[tree.IDKey])] > 0
		page.Items[i] = out
	}
	return page, nil
}

func treeActive(rc *RequestContext, req PageRequest, tree TableTree) bool {
	if tree.WhenParam != "" && rc.ParamOrQuery(tree.WhenParam) == "" {
		return false
	}
	return req.Search() == "" && len(req.Where) == 0
}

// treeRoot reports whether id starts a tree: it has no parent, its parent is
// not among the rows (an orphan), or its parent chain loops back to it (a
// cycle, the self-parent included), so every row is reachable exactly once.
func treeRoot(id string, parentOf map[string]string) bool {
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

func treeKey(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
