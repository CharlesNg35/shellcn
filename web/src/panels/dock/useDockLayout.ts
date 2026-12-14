import { computed } from "vue";
import { useNarrowWorkspace } from "@/composables/useNarrowWorkspace";
import {
  groupOf,
  useDockStore,
  type DockGroup,
  type DockItem,
} from "@/stores/dock";

// Where each dock item shows on screen. The store keeps the layout the user
// chose; on a narrow window the side pane folds into the bottom dock and
// workspace tabs go back to the workspace, and widening restores the split.
export function useDockLayout(connectionId: () => string) {
  const dock = useDockStore();
  const narrow = useNarrowWorkspace();

  function paneOf(item: DockItem): DockGroup | null {
    if (item.tabKey) return narrow.value ? null : "side";
    return narrow.value ? "bottom" : groupOf(item);
  }

  function items(group: DockGroup): DockItem[] {
    return dock.state(connectionId()).items.filter((i) => paneOf(i) === group);
  }

  function activeId(group: DockGroup): string | undefined {
    if (!narrow.value) return dock.activeIdOf(connectionId(), group);
    if (group === "side") return undefined;
    const shown = items("bottom");
    const s = dock.state(connectionId());
    for (const id of [s.lastActiveId, s.activeId, s.sideActiveId]) {
      if (id && shown.some((i) => i.id === id)) return id;
    }
    return shown[0]?.id;
  }

  // Workspace tabs currently shown in the side pane.
  const sideTabs = computed(
    () =>
      new Set(
        items("side")
          .map((i) => i.tabKey)
          .filter((k): k is string => Boolean(k)),
      ),
  );

  const canSplit = computed(() => !narrow.value);

  return { paneOf, items, activeId, sideTabs, canSplit };
}
