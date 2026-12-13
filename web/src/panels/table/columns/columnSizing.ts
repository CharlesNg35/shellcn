import type { Column as ColumnSpec, Row } from "@/types/projection";
import { ColumnType } from "@/types/projection";

export const MIN_COLUMN_PX = 56;
export const MAX_AUTO_COLUMN_PX = 420;
const CELL_PADDING_PX = 32;
// Cell padding, sort icon, a key icon and gaps around the header label.
const HEADER_CHROME_PX = 84;
const SAMPLE_ROWS = 60;

const FIXED_PX: Partial<Record<NonNullable<ColumnSpec["type"]>, number>> = {
  [ColumnType.Icon]: 44,
  [ColumnType.Bool]: 84,
  [ColumnType.RelativeTime]: 84,
  [ColumnType.DateTime]: 196,
};

let measureCtx: CanvasRenderingContext2D | null | undefined;

function context(): CanvasRenderingContext2D | null {
  if (measureCtx !== undefined) return measureCtx;
  try {
    const ctx = document.createElement("canvas").getContext("2d");
    measureCtx = typeof ctx?.measureText === "function" ? ctx : null;
  } catch {
    measureCtx = null;
  }
  if (measureCtx) {
    const family =
      getComputedStyle(document.body).fontFamily || "ui-sans-serif";
    measureCtx.font = `500 14px ${family}`;
  }
  return measureCtx;
}

const widthCache = new Map<string, number>();

// textWidth measures with one shared canvas (falling back to an average glyph
// width where there is no canvas, e.g. tests) and memoizes short strings.
export function textWidth(text: string): number {
  const cached = widthCache.get(text);
  if (cached !== undefined) return cached;
  const ctx = context();
  const width = ctx ? ctx.measureText(text).width : text.length * 7.2;
  if (text.length <= 64) {
    if (widthCache.size > 5000) widthCache.clear();
    widthCache.set(text, width);
  }
  return width;
}

// autoColumnWidth sizes a column to its header and a sample of its rendered
// values, clamped so one long value can't push the rest off-screen.
export function autoColumnWidth(
  col: ColumnSpec,
  rows: readonly Row[],
  render: (row: Row, col: ColumnSpec) => string,
): number {
  const fixed = FIXED_PX[col.type ?? ColumnType.Text];
  const header = !col.label
    ? 0
    : textWidth(col.label) +
      (col.dataType ? textWidth(col.dataType) * 0.75 + 6 : 0) +
      HEADER_CHROME_PX;
  if (fixed) return Math.max(fixed, Math.min(header, MAX_AUTO_COLUMN_PX));
  let widest = 0;
  const n = Math.min(rows.length, SAMPLE_ROWS);
  for (let i = 0; i < n; i++) {
    const text = render(rows[i], col);
    if (text.length > 120) {
      widest = MAX_AUTO_COLUMN_PX;
      break;
    }
    widest = Math.max(widest, textWidth(text));
  }
  const badge = col.type === ColumnType.Badge ? 20 : 0;
  return Math.round(
    Math.min(
      MAX_AUTO_COLUMN_PX,
      Math.max(MIN_COLUMN_PX, header, widest + CELL_PADDING_PX + badge),
    ),
  );
}

// declaredWidthPx reads a manifest width ("12rem", "160px") as pixels.
export function declaredWidthPx(width: string | undefined): number | null {
  if (!width) return null;
  const m = /^(\d+(?:\.\d+)?)(rem|px)?$/.exec(width.trim());
  if (!m) return null;
  const n = Number(m[1]);
  return m[2] === "px" ? n : n * 16;
}
