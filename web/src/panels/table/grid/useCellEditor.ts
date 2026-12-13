import { nextTick, onBeforeUnmount, ref, shallowRef, type Ref } from "vue";
import type { Column as ColumnSpec, Row } from "@/types/projection";

export interface EditingCell {
  rid: string;
  key: string;
}

export interface CellEditorOptions {
  root: () => HTMLElement | null | undefined;
  rowByRid: (rid: string) => Row | undefined;
  colByKey: (key: string) => ColumnSpec | undefined;
  rid: (row: Row) => string;
  coerce: (col: ColumnSpec, prev: unknown, next: unknown) => unknown;
  commit: (
    row: Row,
    col: ColumnSpec,
    prev: unknown,
    next: unknown,
  ) => Promise<unknown>;
  nextEditable: (col: ColumnSpec, step: 1 | -1) => ColumnSpec | undefined;
  onEnd: () => void;
}

export interface CellEditor {
  editing: Ref<EditingCell | null>;
  draft: Ref<unknown>;
  isEditing: (row: Row, col: ColumnSpec) => boolean;
  start: (row: Row, col: ColumnSpec) => void;
  complete: () => Promise<void>;
  cancel: () => void;
  onKeydown: (e: KeyboardEvent) => void;
}

const EDITING_CELL = 'td[data-editing="true"]';
// Overlays a cell editor opens (a Select's option list) live outside the cell;
// a click in them belongs to the edit.
const OVERLAY = '[data-pc-section="overlay"], [data-pc-section="panel"]';

// useCellEditor runs the one inline cell edit a grid allows at a time, as in
// every SQL client: start on double-click, Enter or F2; Enter or a click
// elsewhere commits, Escape cancels and Tab commits and edits the next cell.
export function useCellEditor(o: CellEditorOptions): CellEditor {
  const editing = shallowRef<EditingCell | null>(null);
  const draft = ref<unknown>(null);

  function focusEditor(): void {
    void nextTick(() => {
      const el = o
        .root()
        ?.querySelector<HTMLElement>(
          `${EDITING_CELL} input, ${EDITING_CELL} textarea, ${EDITING_CELL} [tabindex="0"]`,
        );
      el?.focus();
      if (el instanceof HTMLInputElement) el.select();
    });
  }

  function start(row: Row, col: ColumnSpec): void {
    editing.value = { rid: o.rid(row), key: col.key };
    draft.value = row[col.key];
    listen();
    focusEditor();
  }

  function stop(): EditingCell | null {
    const cur = editing.value;
    editing.value = null;
    unlisten();
    return cur;
  }

  async function complete(): Promise<void> {
    const cur = stop();
    if (!cur) return;
    const row = o.rowByRid(cur.rid);
    const col = o.colByKey(cur.key);
    if (row && col) {
      const prev = row[col.key];
      await o.commit(row, col, prev, o.coerce(col, prev, draft.value));
    }
    o.onEnd();
  }

  function cancel(): void {
    if (stop()) o.onEnd();
  }

  async function step(dir: 1 | -1): Promise<void> {
    const cur = editing.value;
    const row = cur && o.rowByRid(cur.rid);
    const col = cur && o.colByKey(cur.key);
    await complete();
    const next = col && o.nextEditable(col, dir);
    if (row && next) start(row, next);
  }

  function onKeydown(e: KeyboardEvent): void {
    if (!editing.value) return;
    const inTextarea = e.target instanceof HTMLTextAreaElement;
    switch (e.key) {
      case "Escape":
        e.preventDefault();
        e.stopPropagation();
        cancel();
        return;
      case "Enter":
        if (inTextarea && !(e.ctrlKey || e.metaKey)) return;
        e.preventDefault();
        e.stopPropagation();
        void complete();
        return;
      case "Tab":
        e.preventDefault();
        e.stopPropagation();
        void step(e.shiftKey ? -1 : 1);
    }
  }

  function onPointerDown(e: PointerEvent): void {
    const target = e.target as Element | null;
    if (!target?.closest) return;
    if (target.closest(EDITING_CELL) || target.closest(OVERLAY)) return;
    void complete();
  }

  let listening = false;
  function listen(): void {
    if (listening) return;
    listening = true;
    document.addEventListener("pointerdown", onPointerDown, true);
  }
  function unlisten(): void {
    if (!listening) return;
    listening = false;
    document.removeEventListener("pointerdown", onPointerDown, true);
  }
  onBeforeUnmount(unlisten);

  function isEditing(row: Row, col: ColumnSpec): boolean {
    const cur = editing.value;
    return Boolean(cur && cur.key === col.key && cur.rid === o.rid(row));
  }

  return { editing, draft, isEditing, start, complete, cancel, onKeydown };
}
