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
	roots := treeRoots(parentOf)
	root := make([]bool, len(rows))
	childCount := make(map[string]int, len(rows))
	for i, r := range rows {
		self := treeKey(r[tree.IDKey])
		root[i] = roots[self]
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

// treeRoots reports which ids start a tree: those with no parent, a parent not
// among the rows (orphans), or a parent chain that loops back to them (a cycle,
// the self-parent included), so every row is reachable exactly once. Each id
// has at most one parent, so one walk per id that stops at anything already
// visited finds every cycle in linear time.
func treeRoots(parentOf map[string]string) map[string]bool {
	const (
		unseen = iota
		onPath
		done
	)
	state := make(map[string]int, len(parentOf))
	roots := make(map[string]bool)
	var path []string
	for id := range parentOf {
		path = path[:0]
		cur := id
		for state[cur] == unseen {
			state[cur] = onPath
			path = append(path, cur)
			p := parentOf[cur]
			if _, known := parentOf[p]; p == "" || !known {
				roots[cur] = true
				break
			}
			cur = p
		}
		if state[cur] == onPath && !roots[cur] {
			for i := len(path) - 1; i >= 0; i-- {
				roots[path[i]] = true
				if path[i] == cur {
					break
				}
			}
		}
		for _, n := range path {
			state[n] = done
		}
	}
	return roots
}

func treeKey(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
