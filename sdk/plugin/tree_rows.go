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

	ids := make(map[string]bool, len(rows))
	for _, r := range rows {
		ids[treeKey(r[tree.IDKey])] = true
	}
	childCount := make(map[string]int, len(rows))
	for _, r := range rows {
		if p := treeKey(r[parentKey]); p != "" && p != treeKey(r[tree.IDKey]) {
			childCount[p]++
		}
	}

	parent := rc.ParamOrQuery(tree.Parent())
	level := make([]R, 0)
	for _, r := range rows {
		p := treeKey(r[parentKey])
		self := treeKey(r[tree.IDKey])
		isRoot := p == "" || p == self || !ids[p]
		if (parent == "" && isRoot) || (parent != "" && p == parent && p != self) {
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

func treeKey(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
