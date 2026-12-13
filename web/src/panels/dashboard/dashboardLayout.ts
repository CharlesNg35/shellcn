import type { DashboardCell } from "@/types/projection";

export const LAYOUT_COLUMNS = 12;
// Rows are short so a content-sized card's height rounds to within a few px.
export const ROW_PX = 16;
export const DEFAULT_ROWS = 20;
export const MIN_ROWS = 6;
export const MIN_COLUMNS = 3;

export interface LayoutItem {
  key: string;
  x: number;
  y: number;
  w: number;
  // Rows; ignored for a content-sized card, whose height follows its content.
  h: number;
}

function defaultWidth(cell: DashboardCell): number {
  return (cell.span ?? 1) >= 2 ? LAYOUT_COLUMNS : LAYOUT_COLUMNS / 2;
}

// The manifest's order and span hints, packed left to right in rows.
export function defaultLayout(cells: DashboardCell[]): LayoutItem[] {
  const items: LayoutItem[] = [];
  let x = 0;
  let y = 0;
  for (const cell of cells) {
    const w = defaultWidth(cell);
    if (x + w > LAYOUT_COLUMNS) {
      x = 0;
      y += DEFAULT_ROWS;
    }
    items.push({ key: cell.key, x, y, w, h: DEFAULT_ROWS });
    x += w;
  }
  return items;
}

function int(v: unknown, min: number, max: number): number | null {
  if (typeof v !== "number" || !Number.isInteger(v)) return null;
  return v < min || v > max ? null : v;
}

function sanitizeItem(raw: unknown): LayoutItem | null {
  if (!raw || typeof raw !== "object") return null;
  const r = raw as Record<string, unknown>;
  if (typeof r.key !== "string" || !r.key) return null;
  const w = int(r.w, MIN_COLUMNS, LAYOUT_COLUMNS);
  const x = w === null ? null : int(r.x, 0, LAYOUT_COLUMNS - w);
  const y = int(r.y, 0, 100_000);
  const h = int(r.h, MIN_ROWS, 1000);
  if (w === null || x === null || y === null || h === null) return null;
  return { key: r.key, x, y, w, h };
}

// A saved layout comes from storage: invalid items are dropped, cells the
// manifest no longer has are forgotten, and new cells go below the rest at
// their default width.
export function mergeLayout(
  saved: unknown,
  cells: DashboardCell[],
): LayoutItem[] {
  const keys = new Set(cells.map((c) => c.key));
  const kept = new Map<string, LayoutItem>();
  if (Array.isArray(saved)) {
    for (const raw of saved) {
      const item = sanitizeItem(raw);
      if (item && keys.has(item.key) && !kept.has(item.key)) {
        kept.set(item.key, item);
      }
    }
  }
  if (!kept.size) return defaultLayout(cells);
  const bottom = Math.max(...[...kept.values()].map((i) => i.y + i.h));
  const added = defaultLayout(cells.filter((c) => !kept.has(c.key))).map(
    (i) => ({ ...i, y: i.y + bottom }),
  );
  return cells.map(
    (c) => kept.get(c.key) ?? added.find((i) => i.key === c.key)!,
  );
}

export function sameLayout(a: LayoutItem[], b: LayoutItem[]): boolean {
  if (a.length !== b.length) return false;
  const byKey = new Map(b.map((i) => [i.key, i]));
  return a.every((i) => {
    const o = byKey.get(i.key);
    return o && o.x === i.x && o.y === i.y && o.w === i.w && o.h === i.h;
  });
}

const rowsOverlap = (a: LayoutItem, b: LayoutItem) =>
  a.y < b.y + b.h && b.y < a.y + a.h;
const colsOverlap = (a: LayoutItem, b: LayoutItem) =>
  a.x < b.x + b.w && b.x < a.x + a.w;

export type Placement = Pick<LayoutItem, "key" | "x" | "y">;

// Where an arrow key sends a card: it trades places with the nearest card that
// way, as dragging onto it does, or goes to the edge when none is there. The
// grid pushes and compacts the rest, so a vertical move only places the card.
export function keyboardMove(
  items: LayoutItem[],
  key: string,
  dx: number,
  dy: number,
): Placement[] | null {
  const a = items.find((i) => i.key === key);
  if (!a) return null;
  const others = items.filter((i) => i.key !== key);
  if (dx) {
    const side = others
      .filter(
        (b) =>
          rowsOverlap(a, b) && (dx > 0 ? b.x >= a.x + a.w : b.x + b.w <= a.x),
      )
      .sort((p, q) => (dx > 0 ? p.x - q.x : q.x + q.w - (p.x + p.w)));
    const b = side[0];
    if (!b) {
      const x = dx > 0 ? LAYOUT_COLUMNS - a.w : 0;
      return x === a.x ? null : [{ key, x, y: a.y }];
    }
    return dx > 0
      ? [
          { key, x: b.x + b.w - a.w, y: a.y },
          { key: b.key, x: a.x, y: b.y },
        ]
      : [
          { key, x: b.x, y: a.y },
          { key: b.key, x: a.x + a.w - b.w, y: b.y },
        ];
  }
  const line = others
    .filter(
      (b) =>
        colsOverlap(a, b) && (dy > 0 ? b.y >= a.y + a.h : b.y + b.h <= a.y),
    )
    .sort((p, q) => (dy > 0 ? p.y - q.y : q.y - p.y));
  const b = line[0];
  if (!b) return null;
  if (dy < 0) return [{ key, x: a.x, y: b.y }];
  const below = Math.max(
    ...line.filter((c) => c.y === b.y).map((c) => c.y + c.h),
  );
  return [{ key, x: a.x, y: below }];
}
