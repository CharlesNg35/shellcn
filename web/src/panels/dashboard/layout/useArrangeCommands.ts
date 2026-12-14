import { nextTick, ref, type Ref } from "vue";
import {
  MAX_SPAN,
  ROW_REM,
  moveKey,
  type LayoutItem,
  type MoveTarget,
} from "./dashboardLayout";

export interface ArrangeLayout {
  layout: Ref<LayoutItem[]>;
  order(keys: string[]): void;
  resize(key: string, size: { span?: number; rows?: number | null }): void;
}

// Keyboard and menu commands of arrange mode, each announced to screen
// readers, with focus kept on the moved cell's arrange button.
export function useArrangeCommands(
  arrange: ArrangeLayout,
  visibleKeys: () => string[],
  labelOf: (key: string) => string,
  grid: Ref<HTMLElement | null>,
) {
  const announcement = ref("");

  // A live region does not repeat identical text, so clear it first.
  async function announce(text: string): Promise<void> {
    announcement.value = "";
    await nextTick();
    announcement.value = text;
  }

  function handleOf(key: string): HTMLElement | null {
    return (
      grid.value?.querySelector<HTMLElement>(
        `[data-drag-handle][data-cell-key="${CSS.escape(key)}"]`,
      ) ?? null
    );
  }

  function currentRows(key: string): number {
    const cell = grid.value?.querySelector<HTMLElement>(
      `[data-test=dashboard-cell][data-cell-key="${CSS.escape(key)}"]`,
    );
    const rem =
      parseFloat(getComputedStyle(document.documentElement).fontSize) || 16;
    return Math.round((cell?.offsetHeight ?? 0) / (ROW_REM * rem));
  }

  async function move(key: string, target: MoveTarget): Promise<void> {
    const keys = visibleKeys();
    const from = keys.indexOf(key);
    const to = {
      first: 0,
      earlier: from - 1,
      later: from + 1,
      last: keys.length - 1,
    }[target];
    const name = labelOf(key);
    if (to < 0 || to >= keys.length || to === from) {
      const edge =
        target === "first" || target === "earlier" ? "first" : "last";
      void announce(`${name} is already ${edge}.`);
      return;
    }
    arrange.order(moveKey(keys, key, to));
    void announce(`${name} moved to position ${to + 1} of ${keys.length}.`);
    await nextTick();
    handleOf(key)?.focus();
  }

  function resize(
    key: string,
    size: { span?: number; rows?: number | null },
  ): void {
    arrange.resize(key, size);
    const name = labelOf(key);
    if (size.span !== undefined) {
      void announce(
        `${name} is ${size.span >= MAX_SPAN ? "full" : "half"} width.`,
      );
    } else if (size.rows === null) {
      void announce(`${name} is back to its natural height.`);
    } else if (size.rows !== undefined) {
      void announce(`${name} is ${size.rows} rows tall.`);
    }
  }

  function dropped(key: string | undefined): void {
    if (!key) return;
    const keys = visibleKeys();
    void announce(
      `${labelOf(key)} moved to position ${keys.indexOf(key) + 1} of ${keys.length}.`,
    );
  }

  return { announcement, move, resize, dropped, currentRows };
}
