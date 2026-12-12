import type { Action, Condition, ResourceType } from "@/types/projection";

function collect(cond: Condition | undefined, out: Set<string>): void {
  if (!cond) return;
  for (const rule of [...(cond.allOf ?? []), ...(cond.anyOf ?? [])]) {
    const top = rule.field?.split(".")[0];
    if (top) out.add(top);
  }
  for (const child of [...(cond.all ?? []), ...(cond.any ?? [])]) {
    collect(child, out);
  }
  collect(cond.not, out);
}

// The row fields a detail view gates on: its header status field and every
// field its tab, tab-variant and detail-action conditions read. Only these may
// be kept with a saved tab, so nothing else in a row reaches localStorage.
export function detailGateFields(
  resource: ResourceType,
  actions: Action[] = [],
): string[] {
  const out = new Set<string>();
  const status = resource.detail.header?.statusField;
  if (status) out.add(status);
  for (const tab of resource.detail.tabs ?? []) {
    collect(tab.visibleWhen, out);
    for (const variant of tab.variants ?? []) collect(variant.visibleWhen, out);
  }
  const detailIds = new Set(resource.actions?.detail ?? []);
  for (const action of actions) {
    if (!detailIds.has(action.id)) continue;
    collect(action.visibleWhen, out);
    collect(action.enabledWhen, out);
  }
  return [...out].sort();
}
