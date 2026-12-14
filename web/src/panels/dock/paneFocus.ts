import { nextTick } from "vue";
import type { DockGroup } from "@/stores/dock";
import { dockTarget } from "./paneDrag";

export type PaneTarget = DockGroup | "workspace";

const PANE_ROOT = '[data-test="dock-side"], [data-test="dock-bottom"]';

function paneOf(connectionId: string, target: PaneTarget): HTMLElement | null {
  if (target === "workspace") {
    return document.querySelector<HTMLElement>(
      `[data-test="workspace-tabs-pane"][data-connection="${CSS.escape(connectionId)}"]`,
    );
  }
  return (
    document
      .querySelector(dockTarget(connectionId, target))
      ?.closest<HTMLElement>(PANE_ROOT) ?? null
  );
}

function tabIn(pane: HTMLElement, itemId?: string): HTMLElement | null {
  if (itemId) {
    const tab = pane.querySelector<HTMLElement>(
      `[data-test="dock-tab-${CSS.escape(itemId)}"] button`,
    );
    if (tab) return tab;
  }
  return pane.querySelector<HTMLElement>(
    '[role="tab"][aria-selected="true"], button[aria-current="true"]',
  );
}

// A move or close unmounts the control that started it, which would drop
// focus to the page. Focus follows the item to its pane's tab instead, or the
// pane itself, or the workspace when the pane is left empty.
export function focusAfterMove(
  connectionId: string,
  target: PaneTarget,
  itemId?: string,
): void {
  void nextTick(() =>
    requestAnimationFrame(() => {
      const pane =
        paneOf(connectionId, target) ?? paneOf(connectionId, "workspace");
      if (!pane) return;
      (tabIn(pane, itemId) ?? pane).focus({ preventScroll: true });
    }),
  );
}
