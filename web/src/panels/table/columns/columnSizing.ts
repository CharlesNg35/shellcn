import type { Column as ColumnSpec, Row } from "@/types/projection";
import { ColumnType, type ColumnPriority } from "@/types/projection";

export const MIN_COLUMN_PX = 56;
export const MAX_AUTO_COLUMN_PX = 420;
export const CELL_PADDING_PX = 32;
// Header padding plus room for the sort arrow a sorted column shows; the
// hover tools overlay the label and take no width.
const HEADER_CHROME_PX = 48;
const KEY_ICON_PX = 16;
// A column whose sampled text runs past this is long text (SQL, messages,
// paths): it yields width to the short columns and takes any spare width.
const LONG_TEXT_PX = 220;
// Long text never shrinks below this to make room for other columns.
export const FLEX_MIN_PX = 180;
// ...unless going down to this brings whole columns after it into view: a
// truncated name (full on hover) beats an Age or State hidden off-screen.
export const FLEX_FLOOR_PX = 120;
const SAMPLE_ROWS = 60;

const FIXED_PX: Partial<Record<NonNullable<ColumnSpec["type"]>, number>> = {
  [ColumnType.Icon]: 44,
  [ColumnType.Bool]: 84,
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

export interface AutoWidth {
  px: number;
  // Long text that flexes to the space the grid has; short columns keep px.
  flex: boolean;
  min: number;
  max: number;
  priority: ColumnPriority | "normal";
}

// autoColumnWidth sizes a column to its header and a sample of its rendered
// values (plus any per-cell chrome such as a link icon), within the column's
// declared bounds, so one long value can't push the rest off-screen.
export function autoColumnWidth(
  col: ColumnSpec,
  rows: readonly Row[],
  render: (row: Row, col: ColumnSpec) => string,
  chrome: (row: Row, col: ColumnSpec) => number = () => 0,
): AutoWidth {
  const type = col.type ?? ColumnType.Text;
  const fixed = FIXED_PX[type];
  const min = Math.max(
    Math.min(MIN_COLUMN_PX, fixed ?? MIN_COLUMN_PX),
    declaredWidthPx(col.minWidth) ?? 0,
  );
  // max bounds growth into spare width; content alone never sizes a column
  // past MAX_AUTO_COLUMN_PX.
  const max = Math.max(min, declaredWidthPx(col.maxWidth) ?? Infinity);
  const clamp = (n: number) =>
    Math.round(Math.min(max, MAX_AUTO_COLUMN_PX, Math.max(min, n)));
  const priority = col.priority ?? "normal";
  const header = !col.label
    ? 0
    : textWidth(col.label) +
      (col.dataType ? textWidth(col.dataType) * 0.75 + 6 : 0) +
      (col.primaryKey || col.foreignKey ? KEY_ICON_PX : 0) +
      HEADER_CHROME_PX;
  if (fixed)
    return {
      px: clamp(Math.max(fixed, header)),
      flex: false,
      min,
      max,
      priority,
    };
  let widest = 0;
  const n = Math.min(rows.length, SAMPLE_ROWS);
  for (let i = 0; i < n; i++) {
    const text = render(rows[i], col);
    if (text.length > 120) {
      widest = MAX_AUTO_COLUMN_PX;
      break;
    }
    widest = Math.max(widest, textWidth(text) + chrome(rows[i], col));
  }
  const badge = type === ColumnType.Badge ? 20 : 0;
  const declared = declaredWidthPx(col.width);
  const textual = type === ColumnType.Text || type === ColumnType.Json;
  const long = Math.max(widest, declared ?? 0) > LONG_TEXT_PX;
  const px =
    declared !== null
      ? Math.round(Math.min(max, Math.max(min, declared)))
      : clamp(Math.max(header, widest + CELL_PADDING_PX + badge));
  // A timestamp cut short reads as a different time; unless the manifest
  // says otherwise it never gets narrower than its content.
  const timeLike =
    type === ColumnType.DateTime || type === ColumnType.RelativeTime;
  return {
    px,
    flex: textual && long && max > min,
    min: timeLike && !col.minWidth ? px : min,
    max,
    priority,
  };
}

export interface FitColumn extends AutoWidth {
  key: string;
  // A width the user set; fitting never changes it.
  locked: boolean;
}

// fitColumns makes the natural widths fit the space the grid has, the way a
// desktop SQL client does. When they overflow, low-priority columns give up
// width first (down to their minimum), then long text (not below FLEX_MIN_PX),
// so the short columns after them stay on screen; high-priority columns keep
// their width. When there is room, long-text columns take it, up to their
// maximum. With no width measured yet, natural widths stand.
export function fitColumns(
  cols: readonly FitColumn[],
  available: number,
  trailing = 0,
): Record<string, number> {
  const out: Record<string, number> = {};
  for (const c of cols) out[c.key] = c.px;
  if (available <= 0) return out;
  const total = () => cols.reduce((sum, c) => sum + out[c.key], 0);
  const free = (c: FitColumn) => !c.locked && c.priority !== "high";

  if (total() > available) {
    const stages: [FitColumn[], (c: FitColumn) => number][] = [
      [
        cols.filter((c) => free(c) && c.priority === "low"),
        (c) => (c.flex ? Math.max(c.min, FLEX_MIN_PX / 2) : c.min),
      ],
      [
        cols.filter((c) => free(c) && c.flex),
        (c) => Math.min(c.px, Math.max(c.min, FLEX_MIN_PX)),
      ],
    ];
    for (const [group, floor] of stages) {
      shrink(group, floor, total() - available, out);
      if (total() <= available) break;
    }
    if (total() > available) {
      pullIntoView(cols, available + trailing, out);
      snapToEdge(cols, available + trailing, out);
    }
    return out;
  }

  const growers = cols.filter((c) => c.flex && !c.locked);
  let spare = available - total();
  // Hand out the spare width in proportion, re-sharing what a capped column
  // cannot take.
  for (let round = 0; round < 4 && spare > 1; round++) {
    const open = growers.filter((c) => out[c.key] < c.max);
    const weight = open.reduce((sum, c) => sum + c.px, 0);
    if (!weight) break;
    let given = 0;
    for (const c of open) {
      const add = Math.min(
        c.max - out[c.key],
        Math.floor((c.px / weight) * spare),
      );
      out[c.key] += add;
      given += add;
    }
    spare -= given;
    if (!given) break;
  }
  return out;
}

// pullIntoView narrows the long-text columns in view, down to FLEX_FLOOR_PX,
// as far as that brings the next whole columns on screen. A high-priority one
// (the pinned name column) stops at FLEX_MIN_PX: still enough to tell rows
// apart, the rest on hover.
function pullIntoView(
  cols: readonly FitColumn[],
  available: number,
  out: Record<string, number>,
): void {
  const floor = (c: FitColumn) =>
    Math.max(c.min, c.priority === "high" ? FLEX_MIN_PX : FLEX_FLOOR_PX);
  const yields = (c: FitColumn) => c.flex && !c.locked;
  let used = 0;
  let cut = 0;
  while (cut < cols.length && used + out[cols[cut]!.key]! <= available) {
    used += out[cols[cut]!.key]!;
    cut++;
  }
  let next = cut;
  let width = used;
  while (next < cols.length) {
    const flex = cols.slice(0, next + 1).filter(yields);
    const room = flex.reduce(
      (sum, c) => sum + Math.max(0, out[c.key]! - floor(c)),
      0,
    );
    const w = out[cols[next]!.key]!;
    // Rounding in shrink can leave a pixel or two over; keep that slack.
    if (width + w + 2 - available > room) break;
    width += w;
    next++;
  }
  if (next === cut) return;
  const flex = cols.slice(0, next).filter(yields);
  shrink(flex, floor, width + 2 - available, out);
}

// snapToEdge makes the view end on a column boundary when columns overflow,
// so no column shows as a sliver cut by the edge. Long text the edge would
// cut narrows to end there when that leaves it readable (FLEX_MIN_PX / 2,
// still a useful prefix before the ellipsis); any
// other column starts just past the edge, the columns before it sharing the
// gap, so short values are never clipped.
function snapToEdge(
  cols: readonly FitColumn[],
  available: number,
  out: Record<string, number>,
): void {
  let used = 0;
  let cut = 0;
  while (cut < cols.length && used + out[cols[cut]!.key]! <= available) {
    used += out[cols[cut]!.key]!;
    cut++;
  }
  const gap = Math.floor(available - used);
  const edge = cols[cut];
  if (!edge || gap <= 0) return;
  const readable = Math.max(
    edge.min,
    Math.min(out[edge.key]!, FLEX_MIN_PX / 2),
  );
  if (
    edge.flex &&
    !edge.locked &&
    edge.priority !== "high" &&
    gap >= readable
  ) {
    out[edge.key] = gap;
    return;
  }
  const before = cols.slice(0, cut).filter((c) => !c.locked);
  if (!before.length) return;
  const growers = before.some((c) => c.flex)
    ? before.filter((c) => c.flex)
    : before;
  const share = Math.floor(gap / growers.length);
  growers.forEach((c, i) => {
    out[c.key] += i === growers.length - 1 ? gap - share * i : share;
  });
}

// shrink takes up to `excess` pixels from a group in proportion to what each
// column can give above its floor.
function shrink(
  group: readonly FitColumn[],
  floor: (c: FitColumn) => number,
  excess: number,
  out: Record<string, number>,
): void {
  const room = group.map((c) => Math.max(0, out[c.key] - floor(c)));
  const total = room.reduce((a, b) => a + b, 0);
  if (!total || excess <= 0) return;
  const take = Math.min(1, excess / total);
  group.forEach((c, i) => {
    out[c.key] = Math.round(out[c.key] - room[i] * take);
  });
}

// declaredWidthPx reads a manifest width ("12rem", "160px") as pixels.
export function declaredWidthPx(width: string | undefined): number | null {
  if (!width) return null;
  const m = /^(\d+(?:\.\d+)?)(rem|px)?$/.exec(width.trim());
  if (!m) return null;
  const n = Number(m[1]);
  return m[2] === "px" ? n : n * 16;
}

// middleEllipsis keeps the head and tail of a value that is wider than px,
// for hashes, image references and paths whose ends carry the meaning.
export function middleEllipsis(text: string, px: number): string {
  if (px <= 0 || textWidth(text) <= px) return text;
  let lo = 0;
  let hi = text.length;
  const cut = (keep: number) =>
    text.slice(0, Math.ceil(keep / 2)) +
    "…" +
    text.slice(text.length - Math.floor(keep / 2));
  while (lo < hi) {
    const mid = Math.ceil((lo + hi) / 2);
    if (textWidth(cut(mid)) <= px) lo = mid;
    else hi = mid - 1;
  }
  return cut(lo);
}
