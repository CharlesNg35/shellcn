import { nextTick, onBeforeUnmount, shallowRef, watch, type Ref } from "vue";
import type { Column as ColumnSpec, Row } from "@/types/projection";

export interface CellPos {
  row: number;
  col: number;
}

export interface CellRange {
  rows: Row[];
  cols: ColumnSpec[];
}

// The tree a treegrid's rows form, by visible row index.
export interface GridTreeKeys {
  item: (
    index: number,
  ) => { expandable: boolean; expanded: boolean; moreOf?: string } | undefined;
  toggle: (index: number) => void;
  expandSiblings: (index: number) => void;
  parentIndex: (index: number) => number;
}

export interface GridKeyboardOptions {
  root: () => HTMLElement | null | undefined;
  rows: Ref<Row[]>;
  columns: Ref<ColumnSpec[]>;
  rid: (row: Row) => string;
  onActivate: (row: Row, col: ColumnSpec, cell: HTMLElement) => void;
  onToggleSelect?: (row: Row) => void;
  onMenu: (cell: HTMLElement, row: Row, col: ColumnSpec) => void;
  copyText: (range: CellRange) => string;
  onCopied?: (range: CellRange) => void;
  scrollToRow?: (index: number) => void;
  onRangeChange?: (rows: number, cols: number) => void;
  tree?: () => GridTreeKeys | null;
}

const PAGE_STEP = 10;

function cssEscape(value: string): string {
  return typeof globalThis.CSS?.escape === "function"
    ? CSS.escape(value)
    : value.replace(/["\\]/g, "\\$&");
}
const CELL = "td[data-col]";

function isEditingTarget(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLElement &&
    Boolean(
      target.closest(
        'input,textarea,select,[contenteditable="true"],[role="combobox"],[role="listbox"]',
      ),
    )
  );
}

// useGridKeyboard gives the grid spreadsheet-style cell focus: one roving
// tab stop, arrow/Tab/Home/End/PageUp/PageDown movement, Shift to extend a
// rectangular range, Ctrl/Cmd+A/C, Enter/F2 to activate and the menu key.
// All of it is DOM-driven (attributes on the focused cells only), so moving
// focus never re-renders the grid.
export function useGridKeyboard(opts: GridKeyboardOptions) {
  const focused = shallowRef<CellPos | null>(null);
  const anchor = shallowRef<CellPos | null>(null);
  let marked: HTMLElement[] = [];
  let selected: HTMLElement[] = [];
  let announced = "";
  let tabStop: HTMLElement | null = null;

  function cellAt(pos: CellPos): HTMLElement | null {
    const row = opts.rows.value[pos.row];
    const col = opts.columns.value[pos.col];
    const root = opts.root();
    if (!row || !col || !root) return null;
    const tr = root.querySelector<HTMLElement>(
      `tr[data-rid="${cssEscape(opts.rid(row))}"]`,
    );
    return (
      tr?.querySelector<HTMLElement>(`td[data-col="${cssEscape(col.key)}"]`) ??
      null
    );
  }

  function posOf(cell: HTMLElement): CellPos | null {
    const key = cell.dataset.col;
    const rid = cell.closest<HTMLElement>("tr[data-rid]")?.dataset.rid;
    if (key === undefined || rid === undefined) return null;
    const col = opts.columns.value.findIndex((c) => c.key === key);
    const row = opts.rows.value.findIndex((r) => opts.rid(r) === rid);
    return col < 0 || row < 0 ? null : { row, col };
  }

  function setTabStop(cell: HTMLElement | null): void {
    if (tabStop && tabStop !== cell) tabStop.tabIndex = -1;
    tabStop = cell;
    if (cell) cell.tabIndex = 0;
  }

  function clearMarks(): void {
    for (const el of marked) el.removeAttribute("data-in-range");
    for (const el of selected) el.removeAttribute("aria-selected");
    marked = [];
    selected = [];
  }

  function select(el: HTMLElement): void {
    el.setAttribute("aria-selected", "true");
    selected.push(el);
  }

  function announceRange(rows: number, cols: number): void {
    const key = `${rows}x${cols}`;
    if (key === announced) return;
    announced = key;
    if (rows * cols > 1) opts.onRangeChange?.(rows, cols);
  }

  function bounds(): { r0: number; r1: number; c0: number; c1: number } | null {
    const a = anchor.value;
    const f = focused.value;
    if (!a || !f) return null;
    return {
      r0: Math.min(a.row, f.row),
      r1: Math.max(a.row, f.row),
      c0: Math.min(a.col, f.col),
      c1: Math.max(a.col, f.col),
    };
  }

  function paintRange(): void {
    clearMarks();
    const b = bounds();
    if (!b || (b.r0 === b.r1 && b.c0 === b.c1)) {
      const f = focused.value;
      const cell = f ? cellAt(f) : null;
      if (cell) select(cell);
      announceRange(1, 1);
      return;
    }
    for (let r = b.r0; r <= b.r1; r++) {
      for (let c = b.c0; c <= b.c1; c++) {
        const el = cellAt({ row: r, col: c });
        if (!el) continue;
        el.setAttribute("data-in-range", "true");
        marked.push(el);
        select(el);
      }
    }
    announceRange(b.r1 - b.r0 + 1, b.c1 - b.c0 + 1);
  }

  function range(): CellRange {
    const b = bounds();
    const f = focused.value;
    if (!b) {
      if (!f) return { rows: [], cols: [] };
      return {
        rows: opts.rows.value.slice(f.row, f.row + 1),
        cols: opts.columns.value.slice(f.col, f.col + 1),
      };
    }
    return {
      rows: opts.rows.value.slice(b.r0, b.r1 + 1),
      cols: opts.columns.value.slice(b.c0, b.c1 + 1),
    };
  }

  function clamp(pos: CellPos): CellPos {
    return {
      row: Math.max(0, Math.min(opts.rows.value.length - 1, pos.row)),
      col: Math.max(0, Math.min(opts.columns.value.length - 1, pos.col)),
    };
  }

  function focusCell(pos: CellPos, extend = false): void {
    if (!opts.rows.value.length || !opts.columns.value.length) return;
    const next = clamp(pos);
    focused.value = next;
    if (!extend) anchor.value = next;
    const cell = cellAt(next);
    if (!cell && opts.scrollToRow) {
      opts.scrollToRow(next.row);
      void nextTick(() => {
        const later = cellAt(next);
        if (later) {
          setTabStop(later);
          later.focus({ preventScroll: false });
          paintRange();
        }
      });
      return;
    }
    if (!cell) return;
    setTabStop(cell);
    cell.focus();
    cell.scrollIntoView?.({ block: "nearest", inline: "nearest" });
    paintRange();
  }

  function onFocusIn(e: FocusEvent): void {
    const cell = (e.target as HTMLElement | null)?.closest?.<HTMLElement>(CELL);
    if (!cell) return;
    const pos = posOf(cell);
    if (!pos) return;
    setTabStop(cell);
    const f = focused.value;
    if (f && f.row === pos.row && f.col === pos.col) return;
    focused.value = pos;
    if (!shiftDown) anchor.value = pos;
    paintRange();
  }

  let shiftDown = false;
  function onMouseDown(e: MouseEvent): void {
    shiftDown = e.shiftKey;
    const cell = (e.target as HTMLElement | null)?.closest?.<HTMLElement>(CELL);
    if (!cell || !e.shiftKey || !focused.value) return;
    const pos = posOf(cell);
    if (!pos) return;
    e.preventDefault();
    focusCell(pos, true);
  }

  function move(e: KeyboardEvent, dRow: number, dCol: number): void {
    const f = focused.value;
    if (!f) return;
    e.preventDefault();
    focusCell({ row: f.row + dRow, col: f.col + dCol }, e.shiftKey);
  }

  // Runs in the capture phase on the focused cell itself; a cell being edited
  // keeps its keys for the editor.
  function onKeyDown(e: KeyboardEvent): void {
    const target = e.target as HTMLElement | null;
    if (!target?.matches?.(CELL)) return;
    if (target.dataset.editing === "true") return;
    handleKey(e, target);
    if (e.defaultPrevented) e.stopPropagation();
  }

  // The treegrid keys on a row's first cell (cells-only focus): Right opens a
  // closed row, Left closes an open one or goes to the parent row, Enter
  // toggles, and * opens every sibling. Elsewhere the arrows move by cell.
  function handleTreeKey(e: KeyboardEvent, f: CellPos): boolean {
    const tree = opts.tree?.();
    const item = tree?.item(f.row);
    if (!tree || !item || e.ctrlKey || e.metaKey || e.altKey) return false;
    if (e.key === "*") {
      e.preventDefault();
      tree.expandSiblings(f.row);
      return true;
    }
    if (f.col !== 0 || e.shiftKey) return false;
    switch (e.key) {
      case "ArrowRight":
        if (!item.expandable || item.expanded) return false;
        e.preventDefault();
        tree.toggle(f.row);
        return true;
      case "ArrowLeft": {
        e.preventDefault();
        if (item.expanded) {
          tree.toggle(f.row);
          return true;
        }
        const parent = tree.parentIndex(f.row);
        if (parent >= 0) focusCell({ row: parent, col: 0 });
        return true;
      }
      case "Enter":
        if (!item.expandable) return false;
        e.preventDefault();
        tree.toggle(f.row);
        return true;
    }
    return false;
  }

  function handleKey(e: KeyboardEvent, cell: HTMLElement): void {
    const f = focused.value;
    if (!f) return;
    if (handleTreeKey(e, f)) return;
    const mod = e.ctrlKey || e.metaKey;
    const lastRow = opts.rows.value.length - 1;
    const lastCol = opts.columns.value.length - 1;
    switch (e.key) {
      case "ArrowUp":
        return mod ? move(e, -f.row, 0) : move(e, -1, 0);
      case "ArrowDown":
        return mod ? move(e, lastRow - f.row, 0) : move(e, 1, 0);
      case "ArrowLeft":
        return mod ? move(e, 0, -f.col) : move(e, 0, -1);
      case "ArrowRight":
        return mod ? move(e, 0, lastCol - f.col) : move(e, 0, 1);
      case "PageUp":
        return move(e, -PAGE_STEP, 0);
      case "PageDown":
        return move(e, PAGE_STEP, 0);
      case "Home":
        return mod ? move(e, -f.row, -f.col) : move(e, 0, -f.col);
      case "End":
        return mod
          ? move(e, lastRow - f.row, lastCol - f.col)
          : move(e, 0, lastCol - f.col);
      // Tab walks the row's cells; at either end it leaves the grid, so a
      // keyboard user is never trapped in a thousand-row page.
      case "Tab": {
        const forward = !e.shiftKey;
        if (forward ? f.col === lastCol : f.col === 0) return;
        e.preventDefault();
        focusCell({ row: f.row, col: f.col + (forward ? 1 : -1) });
        return;
      }
      case "Enter":
      case "F2": {
        const row = opts.rows.value[f.row];
        const col = opts.columns.value[f.col];
        if (!row || !col) return;
        e.preventDefault();
        opts.onActivate(row, col, cell);
        return;
      }
      case " ": {
        const row = opts.rows.value[f.row];
        if (!row || !opts.onToggleSelect) return;
        e.preventDefault();
        opts.onToggleSelect(row);
        return;
      }
      case "Escape":
        if (marked.length) {
          e.preventDefault();
          anchor.value = f;
          paintRange();
        }
        return;
      case "ContextMenu":
        e.preventDefault();
        openMenu(cell, f);
        return;
      case "F10":
        if (e.shiftKey) {
          e.preventDefault();
          openMenu(cell, f);
        }
        return;
    }
    if (mod && e.key.toLowerCase() === "a") {
      e.preventDefault();
      anchor.value = { row: 0, col: 0 };
      focusCell({ row: lastRow, col: lastCol }, true);
    }
  }

  function openMenu(cell: HTMLElement, f: CellPos): void {
    const row = opts.rows.value[f.row];
    const col = opts.columns.value[f.col];
    if (row && col) opts.onMenu(cell, row, col);
  }

  // The native copy event carries clipboardData synchronously, so Ctrl/Cmd+C
  // works on plain-HTTP deployments where the async Clipboard API is absent.
  function onCopy(e: ClipboardEvent): void {
    if (isEditingTarget(e.target)) return;
    const active = document.activeElement;
    if (!(active instanceof HTMLElement) || !active.closest(CELL)) return;
    const selected = window.getSelection()?.toString();
    if (selected) return;
    const r = range();
    if (!r.rows.length || !e.clipboardData) return;
    e.clipboardData.setData("text/plain", opts.copyText(r));
    e.preventDefault();
    opts.onCopied?.(r);
  }

  let bound: HTMLElement | null = null;
  function bind(): void {
    const root = opts.root() ?? null;
    if (root === bound) return;
    unbind();
    bound = root;
    if (!root) return;
    root.addEventListener("focusin", onFocusIn);
    root.addEventListener("mousedown", onMouseDown);
    root.addEventListener("keydown", onKeyDown, true);
    root.addEventListener("copy", onCopy);
  }
  function unbind(): void {
    if (!bound) return;
    bound.removeEventListener("focusin", onFocusIn);
    bound.removeEventListener("mousedown", onMouseDown);
    bound.removeEventListener("keydown", onKeyDown, true);
    bound.removeEventListener("copy", onCopy);
    bound = null;
  }

  // After every repaint the roving tab stop must point at a live cell, so Tab
  // into the grid always lands somewhere and never on a detached node.
  function restoreTabStop(): void {
    bind();
    const f = focused.value ?? { row: 0, col: 0 };
    const cell = cellAt(clamp(f));
    if (cell) setTabStop(cell);
    if (selected.length && !selected[0].isConnected) paintRange();
  }

  watch(
    [opts.rows, opts.columns],
    () => {
      const f = focused.value;
      if (
        f &&
        (f.row >= opts.rows.value.length || f.col >= opts.columns.value.length)
      ) {
        focused.value = null;
        anchor.value = null;
        clearMarks();
      }
      void nextTick(restoreTabStop);
    },
    { flush: "post" },
  );

  onBeforeUnmount(() => {
    unbind();
    clearMarks();
    tabStop = null;
  });

  return { focused, range, focusCell, cellAt, restoreTabStop };
}
