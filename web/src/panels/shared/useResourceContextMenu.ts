import type { MenuItem } from "primevue/menuitem";
import type { Action, Row } from "@/types/projection";
import { RiskLevel } from "@/types/projection";
import { isActionEnabled, isActionShown, riskMenuClass } from "./actionRules";
import { selectionTitle, uniqueTargets } from "./actionTarget";
import { useBlockedRoutes } from "./useBlockedRoutes";
import {
  targetOf,
  useActionRunner,
  type ActionRunnerOptions,
} from "./useActionRunner";

export interface ResourceMenuOptions extends ActionRunnerOptions {
  actions: () => Action[];
}

// useResourceContextMenu turns a resource's manifest actions into a PrimeVue
// menu model for whatever rows were right-clicked (or opened through a row's ⋮
// button), and runs the chosen action with the same confirmation, input and
// bulk rules as the action bar. Panels add their own items around it.
export function useResourceContextMenu(opts: ResourceMenuOptions) {
  const runner = useActionRunner(opts);
  const blockedRoutes = useBlockedRoutes(opts.connectionId);

  function actionItems(records: Row[]): MenuItem[] {
    const items: MenuItem[] = [];
    // Destructive actions trail the menu, after every group, as in the bar.
    const trailing: MenuItem[] = [];
    const groups = new Map<string, MenuItem>();
    const targets = uniqueTargets(records.map(targetOf));
    const count = targets.length;
    for (const action of opts.actions()) {
      if (
        !blockedRoutes.offers(action) ||
        !isActionShown(action, count, records)
      )
        continue;
      const item: MenuItem = {
        key: action.id,
        label: count > 1 ? selectionTitle(action, count) : action.label,
        appIcon: action.icon,
        class: riskMenuClass(action.risk),
        disabled:
          !isActionEnabled(action, records) ||
          runner.busyAction.value === action.id,
        command: () => runner.run(action, targets),
      };
      if (!action.group) {
        (action.risk === RiskLevel.Destructive ? trailing : items).push(item);
        continue;
      }
      let group = groups.get(action.group);
      if (!group) {
        group = { key: `g:${action.group}`, label: action.group, items: [] };
        groups.set(action.group, group);
        items.push(group);
      }
      group.items!.push(item);
    }
    return [...items, ...trailing];
  }

  // model joins the panel's own sections and the action items, separated.
  function model(records: Row[], sections: MenuItem[][] = []): MenuItem[] {
    const out: MenuItem[] = [];
    for (const section of [...sections, actionItems(records)]) {
      if (!section.length) continue;
      if (out.length) out.push({ separator: true });
      out.push(...section);
    }
    return out;
  }

  return { runner, model, actionItems };
}

export type ResourceContextMenu = ReturnType<typeof useResourceContextMenu>;
