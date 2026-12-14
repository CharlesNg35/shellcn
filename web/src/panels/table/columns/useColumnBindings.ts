import { computed, type Ref } from "vue";
import type { Column as ColumnSpec } from "@/types/projection";

export const SELECT_COL_PX = 44;
export const ACTION_COL_PX = 44;

// A small button (preset buttonSize.small): px-2.5 and a 1px border a side,
// a 14px icon with gap-1.5, and its label in text-xs medium.
const SMALL_BUTTON_CHROME_PX = 22;
const SMALL_BUTTON_ICON_PX = 20;
// The inline-action cell keeps its own padding, so the grid density (which
// sets every other cell's) never eats into the buttons.
export const INLINE_CELL_PAD_PX = 8;
const INLINE_GAP_PX = 4;

let measureCtx: OffscreenCanvasRenderingContext2D | null | undefined;

// The rendered width of a small button's label. Browsers measure it in the
// button's own font; without a canvas (tests) a generous per-character width.
export function labelPx(label: string): number {
  if (measureCtx === undefined) {
    measureCtx =
      typeof OffscreenCanvas === "function"
        ? new OffscreenCanvas(1, 1).getContext("2d")
        : null;
  }
  if (!measureCtx) return label.length * 7.5;
  const root = getComputedStyle(document.documentElement);
  const size = parseFloat(root.fontSize || "16") * 0.75;
  measureCtx.font = `500 ${size}px ${getComputedStyle(document.body).fontFamily}`;
  return measureCtx.measureText(label).width;
}

// inlineActionPx is the width of one small labeled button, sized to its label.
export function inlineActionPx(label: string, icon: boolean): number {
  return Math.ceil(
    SMALL_BUTTON_CHROME_PX + (icon ? SMALL_BUTTON_ICON_PX : 0) + labelPx(label),
  );
}

// The inline-action column: its buttons side by side plus the cell padding.
export function inlineColumnPx(buttonWidths: number[]): number {
  if (!buttonWidths.length) return 0;
  return (
    buttonWidths.reduce((sum, w) => sum + w, 0) +
    INLINE_GAP_PX * (buttonWidths.length - 1) +
    2 * INLINE_CELL_PAD_PX
  );
}

export interface ColumnBinding {
  style: Record<string, string>;
  head: Record<string, unknown>;
  cell: Record<string, unknown>;
}

export interface ColumnBindingOptions {
  columns: Ref<ColumnSpec[]>;
  pinnedKeys: Ref<string[]>;
  widthVar: (key: string) => string;
  selectable: Ref<boolean>;
  showDelete: Ref<boolean>;
  showDetail: Ref<boolean>;
  showMenu: Ref<boolean>;
  inlineActionWidths: Ref<number[]>;
}

const STICKY_LEFT = { "data-sticky": "left" };
const STICKY_RIGHT = { "data-sticky": "right" };

function fixedBinding(
  px: number,
  sticky: "left" | "right" | null,
  colIndex: number,
  extra: {
    head?: Record<string, unknown>;
    cell?: Record<string, unknown>;
  } = {},
): ColumnBinding {
  const style: Record<string, string> = {
    width: `${px}px`,
    minWidth: `${px}px`,
  };
  if (sticky) style[sticky] = "0px";
  const mark = sticky === "left" ? STICKY_LEFT : sticky ? STICKY_RIGHT : {};
  return {
    style,
    head: { ...mark, "aria-colindex": colIndex, ...extra.head },
    cell: {
      ...mark,
      role: "gridcell",
      "aria-colindex": colIndex,
      ...extra.cell,
    },
  };
}

// useColumnBindings builds each grid column's style and cell attributes: widths
// from the layout's CSS variables, sticky offsets for pinned columns, and grid
// cell roles with their aria-colindex.
//
// Pinned columns stick at offsets summed from the width variables, so no cell
// is measured to place them.
export function useColumnBindings(o: ColumnBindingOptions) {
  const pinnedSet = computed(() => new Set(o.pinnedKeys.value));
  const anyPinned = computed(() =>
    o.columns.value.some((c) => pinnedSet.value.has(c.key)),
  );

  // Grid columns in order: the checkbox, the data columns, then delete,
  // detail, inline actions and the row menu. aria-colindex counts them all so
  // a screen reader names a cell's position the same way whichever columns
  // are in view.
  const leadColumns = computed(() => (o.selectable.value ? 1 : 0));
  const trailingIndex = computed(() => {
    let next = leadColumns.value + o.columns.value.length + 1;
    const take = (shown: boolean) => (shown ? next++ : 0);
    return {
      delete: take(o.showDelete.value),
      detail: take(o.showDetail.value),
      inline: take(o.inlineActionWidths.value.length > 0),
      menu: take(o.showMenu.value),
      count: next - 1,
    };
  });

  const inlineWidth = computed(() =>
    inlineColumnPx(o.inlineActionWidths.value),
  );

  const extraWidth = computed(
    () =>
      (o.selectable.value ? SELECT_COL_PX : 0) +
      (o.showDelete.value ? ACTION_COL_PX : 0) +
      (o.showDetail.value ? ACTION_COL_PX : 0) +
      (o.showMenu.value ? ACTION_COL_PX : 0) +
      inlineWidth.value,
  );
  // The fixed columns that scroll with the data, after the last data column.
  const trailingWidth = computed(
    () =>
      (o.showDelete.value ? ACTION_COL_PX : 0) +
      (o.showDetail.value ? ACTION_COL_PX : 0) +
      inlineWidth.value,
  );

  // The pinned row-menu column at the right edge; overlays keep clear of it.
  const stickyRightWidth = computed(() =>
    o.showMenu.value ? ACTION_COL_PX : 0,
  );

  const selectBinding = computed(() =>
    fixedBinding(SELECT_COL_PX, anyPinned.value ? "left" : null, 1),
  );
  const deleteBinding = computed(() =>
    fixedBinding(ACTION_COL_PX, null, trailingIndex.value.delete, {
      cell: { class: "text-right" },
    }),
  );
  const detailBinding = computed(() =>
    fixedBinding(ACTION_COL_PX, null, trailingIndex.value.detail, {
      cell: { class: "text-right" },
    }),
  );
  const inlineBinding = computed(() => {
    const b = fixedBinding(
      inlineWidth.value,
      null,
      trailingIndex.value.inline,
      {
        cell: { class: "text-right" },
      },
    );
    const pad = `${INLINE_CELL_PAD_PX}px`;
    b.style.paddingLeft = pad;
    b.style.paddingRight = pad;
    return b;
  });
  const menuBinding = computed(() =>
    fixedBinding(ACTION_COL_PX, "right", trailingIndex.value.menu, {
      head: { class: "p-0" },
      cell: { class: "text-right" },
    }),
  );

  // Bindings are reused while unchanged: a new style or attribute object
  // re-renders every cell of its column.
  let previous = new Map<string, ColumnBinding & { sig: string }>();
  const columnBindings = computed(() => {
    const out = new Map<string, ColumnBinding & { sig: string }>();
    const offsets: string[] = o.selectable.value ? [`${SELECT_COL_PX}px`] : [];
    for (const [i, col] of o.columns.value.entries()) {
      const colIndex = leadColumns.value + i + 1;
      const w = `var(${o.widthVar(col.key)})`;
      const style: Record<string, string> = {
        width: w,
        minWidth: w,
        maxWidth: w,
      };
      const sticky = pinnedSet.value.has(col.key);
      if (sticky) {
        style.left = offsets.length ? `calc(${offsets.join(" + ")})` : "0px";
        offsets.push(w);
      }
      const sig = `${w}|${style.left ?? ""}|${colIndex}`;
      const kept = previous.get(col.key);
      if (kept?.sig === sig) {
        out.set(col.key, kept);
        continue;
      }
      const mark = sticky ? STICKY_LEFT : {};
      out.set(col.key, {
        sig,
        style,
        head: {
          class: "group/th relative",
          "data-col-head": col.key,
          "aria-colindex": colIndex,
          ...mark,
        },
        cell: {
          "data-col": col.key,
          role: "gridcell",
          "aria-colindex": colIndex,
          tabindex: -1,
          class: "overflow-hidden",
          ...mark,
        },
      });
    }
    previous = out;
    return out;
  });

  return {
    pinnedSet,
    colCount: computed(() => trailingIndex.value.count),
    extraWidth,
    trailingWidth,
    stickyRightWidth,
    selectBinding,
    deleteBinding,
    detailBinding,
    inlineBinding,
    menuBinding,
    columnBindings,
  };
}
