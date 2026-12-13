// A job that reads layout in measure() and writes it in apply(). Every job
// queued during a frame is measured before any is applied, so N resizing
// widgets force one layout per frame instead of one each.
export interface LayoutJob<T> {
  // Reads only; null skips apply (e.g. the element is hidden right now).
  measure(): T | null;
  // Writes only.
  apply(value: T): void;
}

const pending = new Set<LayoutJob<unknown>>();
let frame = 0;

// Applying stops once a frame has spent this long; the jobs left keep their
// place at the front of the next frame, so many widgets resizing at once (a
// divider dragged across a grid) refit in turn instead of stalling a frame.
const APPLY_FRAME_BUDGET_MS = 8;

function flush(): void {
  frame = 0;
  const jobs = [...pending];
  pending.clear();
  const values = jobs.map((job) => job.measure());
  const start = performance.now();
  for (let i = 0; i < jobs.length; i += 1) {
    if (i > 0 && performance.now() - start >= APPLY_FRAME_BUDGET_MS) {
      const rest = jobs.slice(i);
      const later = [...pending];
      pending.clear();
      for (const job of [...rest, ...later]) pending.add(job);
      frame = requestAnimationFrame(flush);
      return;
    }
    const value = values[i];
    if (value !== null) jobs[i].apply(value);
  }
}

export function requestLayout<T>(job: LayoutJob<T>): void {
  pending.add(job as LayoutJob<unknown>);
  if (!frame) frame = requestAnimationFrame(flush);
}

export function cancelLayout<T>(job: LayoutJob<T>): void {
  pending.delete(job as LayoutJob<unknown>);
  if (!pending.size && frame) {
    cancelAnimationFrame(frame);
    frame = 0;
  }
}

export function flushLayout(): void {
  if (frame) cancelAnimationFrame(frame);
  frame = 0;
  while (pending.size) {
    const jobs = [...pending];
    pending.clear();
    const values = jobs.map((job) => job.measure());
    jobs.forEach((job, i) => {
      const value = values[i];
      if (value !== null) job.apply(value);
    });
  }
}
