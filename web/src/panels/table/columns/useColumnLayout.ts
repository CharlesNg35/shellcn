import { computed, ref, shallowRef, watch, type Ref } from "vue";
import type { Column as ColumnSpec, Row } from "@/types/projection";
import {
  autoColumnWidth,
  fitColumns,
  MIN_COLUMN_PX,
  type AutoWidth,
} from "./columnSizing";

// ColumnLayoutState is the user's view of a table's columns, kept per table.
export interface ColumnLayoutState {
  order?: string[];
  hidden?: string[];
  widths?: Record<string, number>;
  // undefined pins the first column (the row's name); [] pins nothing.
  pinned?: string[];
}

export interface ColumnLayoutOptions {
  columns: Ref<ColumnSpec[]>;
  rows: Ref<Row[]>;
  render: (row: Row, col: ColumnSpec) => string;
  state: () => ColumnLayoutState;
  save: (state: ColumnLayoutState) => void;
  // The width the data columns can fill (the grid's width less its fixed
  // checkbox and action columns); 0 while unknown.
  available?: () => number;
  // Width of non-sticky columns after the data; once columns overflow they
  // scroll away too, so the view's edge falls that much further right.
  trailing?: () => number;
  // Extra pixels a cell draws next to its text (e.g. a link icon).
  chrome?: (row: Row, col: ColumnSpec) => number;
}

export function useColumnLayout(opts: ColumnLayoutOptions) {
  const layout = ref<ColumnLayoutState>({ ...opts.state() });
  const autoWidths = shallowRef<Record<string, AutoWidth>>({});
  let measuredFor = "";

  function commit(next: ColumnLayoutState): void {
    layout.value = next;
    opts.save({ ...next });
  }

  function reload(): void {
    layout.value = { ...opts.state() };
    measuredFor = "";
  }

  const keys = computed(() => opts.columns.value.map((c) => c.key));

  function measure(col: ColumnSpec): AutoWidth {
    return autoColumnWidth(col, opts.rows.value, opts.render, opts.chrome);
  }
  function measureAll(): Record<string, AutoWidth> {
    return Object.fromEntries(
      opts.columns.value.map((col) => [col.key, measure(col)]),
    );
  }

  // Widths are measured once per column set when data first arrives, so a live
  // refresh never makes the grid jump under the reader.
  watch(
    [keys, () => opts.rows.value.length > 0],
    ([k, hasRows]) => {
      const sig = `${k.join("\u0000")}|${hasRows}`;
      if (sig === measuredFor) return;
      measuredFor = sig;
      autoWidths.value = measureAll();
    },
    { immediate: true },
  );

  const pinnedKeys = computed<string[]>(() => {
    const pinned = layout.value.pinned;
    if (pinned) return pinned.filter((k) => keys.value.includes(k));
    return keys.value.length > 1 ? [keys.value[0]] : [];
  });

  const ordered = computed<ColumnSpec[]>(() => {
    const byKey = new Map(opts.columns.value.map((c) => [c.key, c]));
    const order = layout.value.order ?? [];
    const out: ColumnSpec[] = [];
    for (const key of order) {
      const col = byKey.get(key);
      if (col) {
        out.push(col);
        byKey.delete(key);
      }
    }
    // Columns the user never placed keep their manifest position at the end.
    for (const col of byKey.values()) out.push(col);
    const pinned = new Set(pinnedKeys.value);
    return [
      ...out.filter((c) => pinned.has(c.key)),
      ...out.filter((c) => !pinned.has(c.key)),
    ];
  });

  const hiddenSet = computed(() => new Set(layout.value.hidden ?? []));
  const visible = computed(() =>
    ordered.value.filter((c) => !hiddenSet.value.has(c.key)),
  );

  function isPinned(key: string): boolean {
    return pinnedKeys.value.includes(key);
  }

  const fitted = computed(() => {
    const user = layout.value.widths ?? {};
    const pinned = new Set(pinnedKeys.value);
    return fitColumns(
      visible.value.map((c) => {
        const auto = autoWidths.value[c.key] ?? {
          px: MIN_COLUMN_PX * 2,
          flex: false,
          min: MIN_COLUMN_PX,
          max: MIN_COLUMN_PX * 2,
          priority: "normal" as const,
        };
        return {
          ...auto,
          key: c.key,
          px: user[c.key] ?? auto.px,
          // The pinned column names the row; it keeps its width.
          priority: pinned.has(c.key) ? "high" : auto.priority,
          locked: user[c.key] !== undefined,
        };
      }),
      opts.available?.() ?? 0,
      opts.trailing?.() ?? 0,
    );
  });

  function widthOf(key: string): number {
    return (
      layout.value.widths?.[key] ??
      fitted.value[key] ??
      autoWidths.value[key]?.px ??
      MIN_COLUMN_PX * 2
    );
  }

  function setVisible(visibleKeys: string[]): void {
    const show = new Set(visibleKeys);
    // At least one column must stay, or the grid has nothing to anchor rows to.
    if (!show.size && keys.value.length) show.add(keys.value[0]);
    commit({
      ...layout.value,
      hidden: keys.value.filter((k) => !show.has(k)),
    });
  }

  function hide(key: string): void {
    setVisible(visible.value.map((c) => c.key).filter((k) => k !== key));
  }

  // move places a column at the visible index another column occupies.
  function move(fromKey: string, toKey: string): void {
    if (fromKey === toKey) return;
    const order = ordered.value.map((c) => c.key).filter((k) => k !== fromKey);
    const at = order.indexOf(toKey);
    const fromIndex = ordered.value.findIndex((c) => c.key === fromKey);
    const toIndex = ordered.value.findIndex((c) => c.key === toKey);
    order.splice(fromIndex < toIndex ? at + 1 : at, 0, fromKey);
    commit({ ...layout.value, order });
  }

  function shift(key: string, by: -1 | 1): void {
    const list = visible.value;
    const i = list.findIndex((c) => c.key === key);
    const target = list[i + by];
    if (i < 0 || !target) return;
    move(key, target.key);
  }

  function togglePin(key: string): void {
    const pinned = isPinned(key)
      ? pinnedKeys.value.filter((k) => k !== key)
      : [...pinnedKeys.value, key];
    commit({ ...layout.value, pinned });
  }

  function setWidth(key: string, px: number): void {
    commit({
      ...layout.value,
      widths: {
        ...layout.value.widths,
        [key]: Math.max(MIN_COLUMN_PX, Math.round(px)),
      },
    });
  }

  function autoFit(key: string): void {
    const col = opts.columns.value.find((c) => c.key === key);
    if (!col) return;
    const widths = { ...layout.value.widths };
    delete widths[key];
    autoWidths.value = { ...autoWidths.value, [key]: measure(col) };
    commit({ ...layout.value, widths });
  }

  // autoFitAll drops every width the user set and sizes all columns to the
  // rows on screen now.
  function autoFitAll(): void {
    const next = { ...layout.value };
    delete next.widths;
    autoWidths.value = measureAll();
    commit(next);
  }

  function reset(): void {
    measuredFor = "";
    commit({});
    autoWidths.value = measureAll();
  }

  // Widths live in CSS custom properties on the grid root: resizing rewrites
  // one variable instead of re-rendering every cell of the column.
  const slots = new Map<string, number>();
  function widthVar(key: string): string {
    let n = slots.get(key);
    if (n === undefined) {
      n = slots.size;
      slots.set(key, n);
    }
    return `--cw-${n}`;
  }
  const cssVars = computed<Record<string, string>>(() => {
    const vars: Record<string, string> = {};
    let total = 0;
    for (const col of visible.value) {
      const w = widthOf(col.key);
      total += w;
      vars[widthVar(col.key)] = `${w}px`;
    }
    vars["--grid-cols-w"] = `${total}px`;
    return vars;
  });

  const customized = computed(() => {
    const l = layout.value;
    return Boolean(
      l.order?.length ||
      l.hidden?.length ||
      Object.keys(l.widths ?? {}).length ||
      l.pinned,
    );
  });

  return {
    layout,
    ordered,
    visible,
    pinnedKeys,
    customized,
    cssVars,
    widthVar,
    isPinned,
    widthOf,
    setVisible,
    hide,
    move,
    shift,
    togglePin,
    setWidth,
    autoFit,
    autoFitAll,
    reset,
    reload,
  };
}

export type ColumnLayout = ReturnType<typeof useColumnLayout>;
