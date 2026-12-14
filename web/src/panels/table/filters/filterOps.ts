import type {
  ColumnFilter,
  Column as ColumnSpec,
  FilterOp as FilterOpValue,
} from "@/types/projection";
import { ColumnType, FilterOp } from "@/types/projection";
import { cellJson } from "@/lib/jsonCell";

export const FILTER_OP_LABELS: Record<FilterOpValue, string> = {
  [FilterOp.Contains]: "contains",
  [FilterOp.NotContains]: "does not contain",
  [FilterOp.Starts]: "starts with",
  [FilterOp.Ends]: "ends with",
  [FilterOp.Eq]: "=",
  [FilterOp.Ne]: "≠",
  [FilterOp.Gt]: ">",
  [FilterOp.Gte]: "≥",
  [FilterOp.Lt]: "<",
  [FilterOp.Lte]: "≤",
  [FilterOp.Null]: "is empty",
  [FilterOp.NotNull]: "is not empty",
};

const ORDERED: FilterOpValue[] = [
  FilterOp.Eq,
  FilterOp.Ne,
  FilterOp.Gt,
  FilterOp.Gte,
  FilterOp.Lt,
  FilterOp.Lte,
  FilterOp.Null,
  FilterOp.NotNull,
];
const TEXT: FilterOpValue[] = [
  FilterOp.Contains,
  FilterOp.NotContains,
  FilterOp.Eq,
  FilterOp.Ne,
  FilterOp.Starts,
  FilterOp.Ends,
  FilterOp.Null,
  FilterOp.NotNull,
];
const CHOICE: FilterOpValue[] = [
  FilterOp.Eq,
  FilterOp.Ne,
  FilterOp.Null,
  FilterOp.NotNull,
];

// filterOpsFor is the operator list a column offers: the manifest's own, else
// a default by type (ordering for numbers and dates, choices for flags/badges).
export function filterOpsFor(col: ColumnSpec): FilterOpValue[] {
  if (col.filterOps?.length) return col.filterOps;
  switch (col.type) {
    case ColumnType.Number:
    case ColumnType.Percent:
    case ColumnType.Bytes:
    case ColumnType.Duration:
    case ColumnType.DateTime:
      return ORDERED;
    case ColumnType.Bool:
    case ColumnType.Badge:
      return CHOICE;
    default:
      return TEXT;
  }
}

export function isUnaryOp(op: FilterOpValue): boolean {
  return op === FilterOp.Null || op === FilterOp.NotNull;
}

export function describeFilter(f: ColumnFilter, label: string): string {
  const op = FILTER_OP_LABELS[f.op] ?? f.op;
  return isUnaryOp(f.op) ? `${label} ${op}` : `${label} ${op} ${f.value ?? ""}`;
}

// valueFilter builds the "filter by this value" filter for a cell.
export function valueFilter(
  col: ColumnSpec,
  value: unknown,
  exclude = false,
): ColumnFilter {
  if (value === null || value === undefined || value === "")
    return { field: col.key, op: exclude ? FilterOp.NotNull : FilterOp.Null };
  const text = typeof value === "object" ? cellJson(value) : String(value);
  return {
    field: col.key,
    op: exclude ? FilterOp.Ne : FilterOp.Eq,
    value: text,
  };
}
