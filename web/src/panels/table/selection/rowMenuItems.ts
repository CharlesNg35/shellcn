import type { MenuItem } from "primevue/menuitem";
import type { Column as ColumnSpec, Row } from "@/types/projection";
import { cellCopyText } from "../cells/cellFormat";
import { toJSONText, toTSV } from "./copyFormats";

export interface CopyMenuOptions {
  row: Row;
  col: ColumnSpec | null;
  targets: Row[];
  keys: string[];
  copy: (text: string, what: string) => void;
  // Set for SQL grids: renders the targets as INSERT statements.
  insertText?: (rows: Row[]) => string;
}

function countOf(n: number, word: string): string {
  return n === 1 ? word : `${n} ${word}s`;
}

// copyMenuItems is the row menu's Copy submenu: the clicked value, then the
// target rows as TSV, JSON or SQL, then the column name.
export function copyMenuItems(o: CopyMenuOptions): MenuItem[] {
  const { row, col, targets, keys, copy } = o;
  const n = targets.length;
  const items: MenuItem[] = [];
  if (col)
    items.push({
      label: "Value",
      shortcut: "Ctrl+C",
      command: () => copy(cellCopyText(row[col.key]), "value"),
    });
  items.push(
    {
      label: `${n === 1 ? "Row" : `${n} rows`} as TSV`,
      command: () => copy(toTSV(keys, targets), countOf(n, "row")),
    },
    {
      label: "With header",
      command: () => copy(toTSV(keys, targets, true), countOf(n, "row")),
    },
    {
      label: "As JSON",
      command: () => copy(toJSONText(keys, targets), countOf(n, "row")),
    },
  );
  const insert = o.insertText;
  if (insert)
    items.push({
      label: "As SQL INSERT",
      command: () => copy(insert(targets), countOf(n, "INSERT statement")),
    });
  if (col)
    items.push({
      label: "Column name",
      command: () => copy(col.key, "column name"),
    });
  return items;
}

// filterMenuItems offers "= value" and "exclude value" for a filterable cell;
// shown is the cell's displayed text.
export function filterMenuItems(
  col: ColumnSpec | null,
  shown: string,
  apply: (exclude: boolean) => void,
): MenuItem[] {
  if (!col?.filterable) return [];
  const clip = shown.length > 24 ? `${shown.slice(0, 23)}…` : shown;
  return [
    {
      label: `Filter: ${col.label} = ${clip}`,
      appIcon: { type: "lucide", value: "filter" },
      command: () => apply(false),
    },
    {
      label: `Exclude ${clip}`,
      appIcon: { type: "lucide", value: "filter-x" },
      command: () => apply(true),
    },
  ];
}
