// A column change reflows every scrollback line, a row change reflows none. So
// a short buffer resizes at once, and a long one follows rows at once but takes
// the new width only once a drag pauses.
export const REFLOW_LINE_THRESHOLD = 200;
export const COLUMN_RESIZE_DELAY_MS = 100;

// Reflows run from a shared queue, a few milliseconds' worth per frame, so a
// grid of long scrollbacks resizing together never freezes a whole frame.
const REFLOW_FRAME_BUDGET_MS = 8;
const reflows = new Map<object, () => void>();
let reflowFrame = 0;

function runReflows(): void {
  reflowFrame = 0;
  const start = performance.now();
  for (const [owner, reflow] of reflows) {
    reflows.delete(owner);
    reflow();
    if (performance.now() - start >= REFLOW_FRAME_BUDGET_MS) break;
  }
  if (reflows.size) reflowFrame = requestAnimationFrame(runReflows);
}

function queueReflow(owner: object, reflow: () => void): void {
  reflows.set(owner, reflow);
  if (!reflowFrame) reflowFrame = requestAnimationFrame(runReflows);
}

export interface Resizable {
  cols: number;
  rows: number;
  buffer: { normal: { length: number } };
  resize(cols: number, rows: number): void;
}

export function createResizeDebouncer(
  target: () => Resizable | null,
  delay = COLUMN_RESIZE_DELAY_MS,
) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pendingCols = 0;
  const owner = {};

  function cancel(): void {
    clearTimeout(timer);
    timer = undefined;
    reflows.delete(owner);
    if (!reflows.size && reflowFrame) {
      cancelAnimationFrame(reflowFrame);
      reflowFrame = 0;
    }
  }

  function now(cols: number, rows: number): void {
    cancel();
    const t = target();
    if (t && (t.cols !== cols || t.rows !== rows)) t.resize(cols, rows);
  }

  function reflow(): void {
    const t = target();
    if (t && t.cols !== pendingCols) t.resize(pendingCols, t.rows);
  }

  function flush(): void {
    timer = undefined;
    queueReflow(owner, reflow);
  }

  function resize(cols: number, rows: number): void {
    const t = target();
    if (!t) return;
    if (t.buffer.normal.length < REFLOW_LINE_THRESHOLD) {
      now(cols, rows);
      return;
    }
    if (t.rows !== rows) t.resize(t.cols, rows);
    if (t.cols === cols) {
      cancel();
      return;
    }
    pendingCols = cols;
    clearTimeout(timer);
    timer = setTimeout(flush, delay);
  }

  return { resize, now, cancel };
}
