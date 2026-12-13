import { nextTick, shallowRef } from "vue";
import type { DockGroup } from "@/stores/dock";

// What is being dragged towards a pane: a dock item, or a workspace tab that
// opens as a new item.
export interface PaneDrag {
  connectionId: string;
  itemId?: string;
  tabKey?: string;
  from?: DockGroup;
}

export const PANE_DRAG_TYPE = "application/x-shellcn-pane";

// dragover cannot read the transfer data, so the drag in flight is kept here.
export const paneDrag = shallowRef<PaneDrag | null>(null);

export function startPaneDrag(e: DragEvent, drag: PaneDrag): void {
  paneDrag.value = drag;
  if (!e.dataTransfer) return;
  e.dataTransfer.effectAllowed = "move";
  e.dataTransfer.setData(PANE_DRAG_TYPE, drag.itemId ?? drag.tabKey ?? "");
}

export function endPaneDrag(): void {
  paneDrag.value = null;
}

export function dockTarget(connectionId: string, group: DockGroup): string {
  return `[data-dock-pane="${group}"][data-connection="${CSS.escape(connectionId)}"]`;
}

// Focuses the side pane of a connection's workspace, once it is on the page.
export function focusSidePane(connectionId: string): void {
  void nextTick(() =>
    document
      .querySelector(dockTarget(connectionId, "side"))
      ?.closest<HTMLElement>("section")
      ?.focus(),
  );
}
