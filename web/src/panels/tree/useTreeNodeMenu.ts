import { computed, shallowRef } from "vue";
import type { MenuItem } from "primevue/menuitem";
import {
  rowRef,
  type Action,
  type ResourceType,
  type Row,
} from "@/types/projection";
import { actionsByIds } from "../shared/actionRules";
import { useResourceContextMenu } from "../shared/useResourceContextMenu";

// TreeMenuTarget is the node a context menu was opened on: a resource row, a
// group, or a resource list, plus what is needed to open or reload it.
export interface TreeMenuTarget {
  key: string;
  label: string;
  row?: Row;
  groupKey?: string;
  resourceKind?: string;
  listParams?: Record<string, string>;
  parentParams?: Record<string, string>;
  qualifier: string;
  expandable: boolean;
}

export interface TreeNodeMenuOptions {
  connectionId: () => string;
  actions: () => Action[];
  resource: (kind: string) => ResourceType | undefined;
  open: (target: TreeMenuTarget) => void;
  openPinned: (target: TreeMenuTarget) => void;
  refresh: (target: TreeMenuTarget) => void;
  onDone: (action: Action) => void;
}

// useTreeNodeMenu offers a tree node's navigation (open, open in its own tab,
// refresh) and the manifest actions of its resource through the shared
// resource menu, so a node acts exactly like its row in a table.
export function useTreeNodeMenu(opts: TreeNodeMenuOptions) {
  const target = shallowRef<TreeMenuTarget | null>(null);

  function nodeActions(): Action[] {
    const kind = rowRef(target.value?.row)?.kind;
    const res = kind ? opts.resource(kind) : undefined;
    if (!res) return [];
    const ids = new Set([
      ...(res.actions?.row ?? []),
      ...(res.actions?.detail ?? []),
    ]);
    return actionsByIds(opts.actions(), [...ids]);
  }

  const menu = useResourceContextMenu({
    connectionId: opts.connectionId,
    scope: () => target.value?.parentParams,
    actions: nodeActions,
    onDone: (action) => opts.onDone(action),
  });

  const model = computed<MenuItem[]>(() => {
    const t = target.value;
    if (!t) return [];
    const nav: MenuItem[] = [
      {
        key: "open",
        label: "Open",
        appIcon: { type: "lucide", value: "arrow-up-right" },
        command: () => opts.open(t),
      },
      {
        key: "open-pinned",
        label: "Open in a new tab",
        appIcon: { type: "lucide", value: "pin" },
        command: () => opts.openPinned(t),
      },
    ];
    if (t.expandable)
      nav.push({
        key: "refresh",
        label: "Refresh",
        appIcon: { type: "lucide", value: "refresh-cw" },
        command: () => opts.refresh(t),
      });
    return menu.model(t.row ? [t.row] : [], [nav]);
  });

  return { menu, target, model };
}
