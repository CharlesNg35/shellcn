import type { PlanColumn, PlanNode, QueryPlan } from "./queryResults";

export interface PlanRow {
  id: string;
  depth: number;
  node: PlanNode;
  hasChildren: boolean;
}

// planRows lists the visible plan nodes depth-first; a collapsed node hides
// its subtree.
export function planRows(plan: QueryPlan, collapsed: Set<string>): PlanRow[] {
  const out: PlanRow[] = [];
  const walk = (nodes: PlanNode[], depth: number, prefix: string) => {
    nodes.forEach((node, i) => {
      const id = prefix ? `${prefix}.${i}` : String(i);
      const hasChildren = (node.children?.length ?? 0) > 0;
      out.push({ id, depth, node, hasChildren });
      if (hasChildren && !collapsed.has(id)) {
        walk(node.children!, depth + 1, id);
      }
    });
  };
  walk(plan.nodes, 0, "");
  return out;
}

// hottest finds, per numeric column, the largest value in the whole plan, so
// the node that dominates time or cost can be shaded.
export function hottest(plan: QueryPlan): Record<string, number> {
  const max: Record<string, number> = {};
  const numeric = plan.columns.filter((c) => c.numeric).map((c) => c.key);
  const walk = (nodes: PlanNode[]) => {
    for (const node of nodes) {
      for (const key of numeric) {
        const v = node.values?.[key];
        if (typeof v === "number" && v > (max[key] ?? -Infinity)) max[key] = v;
      }
      walk(node.children ?? []);
    }
  };
  walk(plan.nodes);
  return max;
}

export function planValue(row: PlanRow, column: PlanColumn): string {
  const v = row.node.values?.[column.key];
  if (v === undefined || v === null) return "";
  if (typeof v === "number") {
    return v.toLocaleString(undefined, { maximumFractionDigits: 3 });
  }
  return String(v);
}
