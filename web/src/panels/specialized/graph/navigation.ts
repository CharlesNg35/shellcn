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
