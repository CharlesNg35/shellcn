import type { Ref } from "vue";
import { useTabHost } from "@/composables/useTabHost";
import { closeScope } from "@/stores/closeGuards";
import { useDockStore, type DockGroup } from "@/stores/dock";
import { useCloseConfirm } from "../core/closeGuard";
import { useDockLayout } from "./useDockLayout";
import { focusAfterMove } from "./paneFocus";

export function otherGroup(group: DockGroup): DockGroup {
  return group === "side" ? "bottom" : "side";
}

// Registers a dock pane with the tab shortcuts, so they act on it while it
// holds focus and can send its tab to the other pane.
export function useDockPane(
  connectionId: () => string,
  group: DockGroup,
  el: Readonly<Ref<HTMLElement | null>>,
): void {
  const dock = useDockStore();
  const confirmClose = useCloseConfirm();
  const layout = useDockLayout(connectionId);
  const isWorkspaceTab = (id: string) =>
    Boolean(dock.state(connectionId()).items.find((i) => i.id === id)?.tabKey);
  useTabHost({
    tabs: () => layout.items(group).map((i) => i.id),
    active: () => layout.activeId(group),
    activate: (id) => dock.activate(connectionId(), id),
    close: (id) => {
      const target = isWorkspaceTab(id) ? "workspace" : group;
      void confirmClose(closeScope("dock", connectionId(), id), () => {
        dock.close(connectionId(), id);
        focusAfterMove(connectionId(), target);
      });
    },
    move: (id) => {
      if (!layout.canSplit.value) return;
      const toWorkspace = isWorkspaceTab(id);
      dock.move(connectionId(), id, otherGroup(group));
      focusAfterMove(
        connectionId(),
        toWorkspace ? "workspace" : otherGroup(group),
        toWorkspace ? undefined : id,
      );
    },
    el: () => el.value,
  });
}
