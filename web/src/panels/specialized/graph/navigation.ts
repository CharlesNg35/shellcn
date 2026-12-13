export type Direction = "up" | "down" | "left" | "right";

export interface Box {
  id: string;
  x: number;
  y: number;
  width: number;
  height: number;
}

export const ARROW_DIRECTIONS: Record<string, Direction> = {
  ArrowUp: "up",
  ArrowDown: "down",
  ArrowLeft: "left",
  ArrowRight: "right",
};

// Off-axis distance counts double, so the move follows the arrow rather than
// jumping to a closer node beside it.
const OFF_AXIS_WEIGHT = 2;

export function nearestInDirection(
  from: Box,
  boxes: Box[],
  direction: Direction,
): string | null {
  const cx = from.x + from.width / 2;
  const cy = from.y + from.height / 2;
  let best: string | null = null;
  let bestScore = Infinity;
  for (const box of boxes) {
    if (box.id === from.id) continue;
    const dx = box.x + box.width / 2 - cx;
    const dy = box.y + box.height / 2 - cy;
    const [along, across] =
      direction === "left" || direction === "right" ? [dx, dy] : [dy, dx];
    const ahead =
      direction === "right" || direction === "down" ? along : -along;
    if (ahead <= 0) continue;
    const score = ahead + OFF_AXIS_WEIGHT * Math.abs(across);
    if (score < bestScore) {
      bestScore = score;
      best = box.id;
    }
  }
  return best;
}

export interface Rect {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

export interface Screen {
  x: number;
  y: number;
  zoom: number;
  width: number;
  height: number;
  // Screen areas drawn over the canvas, such as the minimap.
  occluded?: Rect[];
}

function screenRect(box: Box, s: Screen): Rect {
  const left = box.x * s.zoom + s.x;
  const top = box.y * s.zoom + s.y;
  return {
    left,
    top,
    right: left + box.width * s.zoom,
    bottom: top + box.height * s.zoom,
  };
}

function overlap(a: Rect, b: Rect): number {
  const w = Math.min(a.right, b.right) - Math.max(a.left, b.left);
  const h = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top);
  return w > 0 && h > 0 ? w * h : 0;
}

// The share of a node's area the user can see: inside the canvas and not
// under an overlay.
export function visibleFraction(box: Box, s: Screen): number {
  const r = screenRect(box, s);
  const area = (r.right - r.left) * (r.bottom - r.top);
  if (area <= 0) return 0;
  const canvas = { left: 0, top: 0, right: s.width, bottom: s.height };
  let seen = overlap(r, canvas);
  for (const o of s.occluded ?? []) seen -= overlap(r, o);
  return Math.max(0, seen / area);
}

export function fullyOnScreen(box: Box, s: Screen): boolean {
  return visibleFraction(box, s) > 0.999;
}

// Any part on screen: Vue Flow mounts a node as soon as it intersects the
// viewport.
export function partlyOnScreen(box: Box, s: Screen): boolean {
  const r = screenRect(box, s);
  return r.right > 0 && r.bottom > 0 && r.left < s.width && r.top < s.height;
}

// The node best placed to take over focus: the most visible, then the most
// central, so it stays mounted when panels open around the canvas.
export function bestOnScreen(boxes: Box[], s: Screen): string | null {
  let best: string | null = null;
  let bestScore = -Infinity;
  for (const box of boxes) {
    const seen = visibleFraction(box, s);
    if (seen <= 0) continue;
    const r = screenRect(box, s);
    const dx = (r.left + r.right) / 2 - s.width / 2;
    const dy = (r.top + r.bottom) / 2 - s.height / 2;
    const offCentre = Math.hypot(dx, dy) / Math.hypot(s.width, s.height);
    const score = Math.round(seen * 4) - offCentre;
    if (score > bestScore) {
      bestScore = score;
      best = box.id;
    }
  }
  return best;
}
