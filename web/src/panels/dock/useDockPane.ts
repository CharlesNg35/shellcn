import type { Ref } from "vue";
import { useTabHost } from "@/composables/useTabHost";
import { closeScope } from "@/stores/closeGuards";
import { useDockStore, type DockGroup } from "@/stores/dock";
import { useCloseConfirm } from "../core/closeGuard";
import { useDockLayout } from "./useDockLayout";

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
  useTabHost({
    tabs: () => layout.items(group).map((i) => i.id),
    active: () => layout.activeId(group),
    activate: (id) => dock.activate(connectionId(), id),
    close: (id) =>
      void confirmClose(closeScope("dock", connectionId(), id), () =>
        dock.close(connectionId(), id),
      ),
    move: (id) => {
      if (layout.canSplit.value)
        dock.move(connectionId(), id, otherGroup(group));
    },
    el: () => el.value,
  });
}
