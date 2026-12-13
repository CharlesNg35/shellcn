import {
  computed,
  nextTick,
  ref,
  onBeforeUnmount,
  onMounted,
  watch,
  type Ref,
} from "vue";
import { useElementSize, usePreferredReducedMotion } from "@vueuse/core";
import type { GridItemHTMLElement, GridStack, GridStackNode } from "gridstack";
import {
  keyboardMove,
  LAYOUT_COLUMNS,
  MIN_COLUMNS,
  MIN_ROWS,
  ROW_PX,
  type LayoutItem,
} from "./dashboardLayout";

// Below this grid width the cards stack in one column and cannot be moved.
const ONE_COLUMN_BELOW_PX = 768;

export const DRAG_HANDLE = "[data-dashboard-drag]";

interface Options {
  container: Ref<HTMLElement | null>;
  layout: Ref<LayoutItem[]>;
  // Re-sync with the DOM whenever the rendered cells change.
  keys: () => string[];
  onChange: (items: LayoutItem[]) => void;
}

function toItem(n: GridStackNode): LayoutItem | null {
  if (typeof n.id !== "string") return null;
  return { key: n.id, x: n.x ?? 0, y: n.y ?? 0, w: n.w ?? 1, h: n.h ?? 1 };
}

// Binds gridstack to cells Vue renders as `.grid-stack-item[gs-id]`. User
// moves are reported through onChange, and a layout set from outside (a
// restore or a reset) is applied to the grid.
export function useGridStack({ container, layout, keys, onChange }: Options) {
  let grid: GridStack | null = null;
  let sizer: ResizeObserver | null = null;
  const reducedMotion = usePreferredReducedMotion();
  const { width } = useElementSize(container);
  const editable = computed(() => width.value >= ONE_COLUMN_BELOW_PX);
  const ready = ref(false);

  function items(): LayoutItem[] {
    if (!grid || grid.getColumn() !== LAYOUT_COLUMNS) return layout.value;
    return grid.engine.nodes
      .map(toItem)
      .filter((i): i is LayoutItem => i !== null);
  }

  function element(key: string): GridItemHTMLElement | undefined {
    return grid?.getGridItems().find((el) => el.gridstackNode?.id === key);
  }

  function observeContent(el: GridItemHTMLElement): void {
    if (!el.gridstackNode?.sizeToContent) return;
    const body = el.querySelector(
      ".grid-stack-item-content",
    )?.firstElementChild;
    if (body) sizer?.observe(body);
  }

  function sync(): void {
    const g = grid;
    const root = container.value;
    if (!g || !root) return;
    g.batchUpdate();
    for (const node of [...g.engine.nodes]) {
      if (node.el && !root.contains(node.el)) {
        g.removeWidget(node.el, false, false);
      }
    }
    for (const el of root.querySelectorAll<GridItemHTMLElement>(
      ":scope > .grid-stack-item",
    )) {
      if (!el.gridstackNode) {
        g.makeWidget(el);
        observeContent(el);
      }
    }
    g.batchUpdate(false);
  }

  function applyLayout(next: LayoutItem[]): void {
    const g = grid;
    if (!g || g.getColumn() !== LAYOUT_COLUMNS) return;
    g.batchUpdate();
    for (const item of next) {
      const el = element(item.key);
      const n = el?.gridstackNode;
      if (!el || !n) continue;
      if (n.x === item.x && n.y === item.y && n.w === item.w && n.h === item.h)
        continue;
      g.update(el, {
        x: item.x,
        y: item.y,
        w: item.w,
        ...(n.sizeToContent ? {} : { h: item.h }),
      });
    }
    g.batchUpdate(false);
  }

  function updateEditable(): void {
    grid?.enableMove(editable.value);
    grid?.enableResize(editable.value);
  }

  let disposed = false;
  let settle: ReturnType<typeof setTimeout> | undefined;

  // Cards animate only while the user arranges them (and not at all with
  // reduced motion); a card growing with its content just takes its size.
  function animateArranging(): void {
    clearTimeout(settle);
    grid?.setAnimation(reducedMotion.value !== "reduce");
  }

  function settleArranging(): void {
    clearTimeout(settle);
    settle = setTimeout(() => grid?.setAnimation(false), 400);
  }

  // gridstack is loaded with the first arrangeable dashboard, not up front.
  onMounted(async () => {
    let GridStack: typeof import("./gridstackModule").GridStack;
    try {
      ({ GridStack } = await import("./gridstackModule"));
    } catch {
      // Without the arranger the cards still show, stacked.
      ready.value = true;
      return;
    }
    const root = container.value;
    if (disposed || !root) return;
    grid = GridStack.init(
      {
        column: LAYOUT_COLUMNS,
        cellHeight: ROW_PX,
        margin: 6,
        animate: false,
        handle: DRAG_HANDLE,
        resizable: { handles: "e,se,s,w,sw" },
        columnOpts: {
          breakpoints: [{ w: ONE_COLUMN_BELOW_PX, c: 1 }],
          layout: "list",
        },
      },
      root,
    );
    if (!grid) return;
    if (typeof ResizeObserver !== "undefined") {
      sizer = new ResizeObserver((entries) => {
        for (const entry of entries) {
          const item =
            entry.target.closest<GridItemHTMLElement>(".grid-stack-item");
          if (item?.gridstackNode) grid?.resizeToContent(item);
        }
      });
    }
    for (const el of grid.getGridItems()) observeContent(el);
    ready.value = true;
    // Only what the user did is saved: content-sized cards also change
    // the layout as their content grows, and that is not an arrangement.
    grid.on("dragstart resizestart", () => animateArranging());
    grid.on("dragstop resizestop", () => {
      settleArranging();
      setTimeout(() => {
        if (grid?.getColumn() === LAYOUT_COLUMNS) onChange(items());
      });
    });
    updateEditable();
  });

  watch(editable, updateEditable);

  watch(keys, () => void nextTick(sync), { flush: "post" });
  watch(layout, (next) => applyLayout(next));

  onBeforeUnmount(() => {
    disposed = true;
    clearTimeout(settle);
    sizer?.disconnect();
    sizer = null;
    grid?.offAll();
    grid?.destroy(false);
    grid = null;
  });

  // Keyboard equivalents of dragging and resizing.
  function move(key: string, dx: number, dy: number): boolean {
    const g = grid;
    if (!g || !editable.value) return false;
    const placements = keyboardMove(items(), key, dx, dy);
    if (!placements) return false;
    animateArranging();
    g.batchUpdate();
    for (const p of placements) {
      const el = element(p.key);
      if (el) g.update(el, { x: p.x, y: p.y });
    }
    g.batchUpdate(false);
    settleArranging();
    onChange(items());
    return true;
  }

  function resize(key: string, dw: number, dh: number): boolean {
    const el = element(key);
    const n = el?.gridstackNode;
    if (!grid || !el || !n || !editable.value) return false;
    const w = Math.min(
      Math.max(MIN_COLUMNS, (n.w ?? 1) + dw),
      LAYOUT_COLUMNS - (n.x ?? 0),
    );
    const h = n.sizeToContent
      ? n.h
      : Math.max(MIN_ROWS, (n.h ?? MIN_ROWS) + dh);
    if (w === n.w && h === n.h) return false;
    animateArranging();
    grid.update(el, { w, h });
    settleArranging();
    onChange(items());
    return true;
  }

  return { editable, ready, move, resize };
}
