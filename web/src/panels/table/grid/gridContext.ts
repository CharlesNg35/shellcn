import {
  inject,
  provide,
  type ComputedRef,
  type InjectionKey,
  type Ref,
} from "vue";
import type { TextMatcher } from "@/lib/textMatch";
import type {
  Action,
  Column as ColumnSpec,
  Icon,
  ResourceIdentity,
  Row,
} from "@/types/projection";
import type { ColumnBinding } from "../columns/useColumnBindings";
import type { CellEditor } from "./useCellEditor";
import type { CellReveal } from "../cells/useCellReveal";

// GridContext is what the grid's rows and header read from the table panel:
// the column layout, what each cell shows and the row-level actions. Rows get
// it by injection so their props stay a handful of plain values and an
// unchanged row skips re-rendering when the virtual window moves.
export interface GridContext {
  columnBinding: (key: string) => ColumnBinding;
  selectBinding: ComputedRef<ColumnBinding>;
  deleteBinding: ComputedRef<ColumnBinding>;
  detailBinding: ComputedRef<ColumnBinding>;
  inlineBinding: ComputedRef<ColumnBinding>;
  menuBinding: ComputedRef<ColumnBinding>;
  selectable: Ref<boolean>;
  showDelete: Ref<boolean>;
  showDetail: Ref<boolean>;
  showMenu: Ref<boolean>;
  // A row's main actions, shown as buttons beside its menu.
  inlineActions: ComputedRef<Action[]>;
  inlineBusy: (row: Row) => string | null;
  runInline: (action: Action, row: Row) => void;
  staged: Ref<boolean>;
  rid: (row: Row) => string;
  rowClass: (row: Row) => string;
  cellClass: (row: Row, col: ColumnSpec) => string;
  display: (row: Row, col: ColumnSpec) => string;
  // The text a cell shows at its current width (middle-truncated if asked).
  fitText: (row: Row, col: ColumnSpec) => string;
  // What the search and column filters match in a column's cells, if any.
  matchFor: (key: string) => TextMatcher | null;
  iconCell: (row: Row, col: ColumnSpec) => Icon | null;
  linkRef: (row: Row, col: ColumnSpec) => ResourceIdentity | null;
  openLink: (ref: ResourceIdentity) => void;
  canJsonEditCell: (col: ColumnSpec) => boolean;
  openJsonEdit: (row: Row, col: ColumnSpec) => void;
  canDelete: (row: Row) => boolean;
  isDeleted: (row: Row) => boolean;
  onDeleteClick: (row: Row) => void;
  openDetail: (row: Row) => void;
  onRowMenuButton: (event: Event, row: Row) => void;
  toggleInSelection: (row: Row) => void;
  toggleTree: (row: Row) => void;
  loadMoreTree: (parentId: string) => void;
  editor: CellEditor;
  reveal: CellReveal;
}

const KEY: InjectionKey<GridContext> = Symbol("grid");

export function provideGrid(ctx: GridContext): void {
  provide(KEY, ctx);
}

export function useGrid(): GridContext {
  const ctx = inject(KEY);
  if (!ctx) throw new Error("grid context missing");
  return ctx;
}
