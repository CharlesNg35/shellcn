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

export interface Screen {
  x: number;
  y: number;
  zoom: number;
  width: number;
  height: number;
}

function screenRect(box: Box, s: Screen) {
  const left = box.x * s.zoom + s.x;
  const top = box.y * s.zoom + s.y;
  return {
    left,
    top,
    right: left + box.width * s.zoom,
    bottom: top + box.height * s.zoom,
  };
}

export function fullyOnScreen(box: Box, s: Screen): boolean {
  const r = screenRect(box, s);
  return (
    r.left >= 0 && r.top >= 0 && r.right <= s.width && r.bottom <= s.height
  );
}

// Any part on screen: Vue Flow mounts a node as soon as it intersects the
// viewport.
export function partlyOnScreen(box: Box, s: Screen): boolean {
  const r = screenRect(box, s);
  return r.right > 0 && r.bottom > 0 && r.left < s.width && r.top < s.height;
}

function closest(from: Box, boxes: Box[]): string | null {
  const cx = from.x + from.width / 2;
  const cy = from.y + from.height / 2;
  let best: string | null = null;
  let bestDistance = Infinity;
  for (const box of boxes) {
    const d = Math.hypot(
      box.x + box.width / 2 - cx,
      box.y + box.height / 2 - cy,
    );
    if (d < bestDistance) {
      bestDistance = d;
      best = box.id;
    }
  }
  return best;
}

// The node nearest to `from` that is fully on screen, else one partly on it.
export function nearestOnScreen(
  from: Box,
  boxes: Box[],
  s: Screen,
): string | null {
  return (
    closest(
      from,
      boxes.filter((b) => fullyOnScreen(b, s)),
    ) ??
    closest(
      from,
      boxes.filter((b) => partlyOnScreen(b, s)),
    )
  );
}
