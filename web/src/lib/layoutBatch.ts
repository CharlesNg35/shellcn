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

function flush(): void {
  frame = 0;
  const jobs = [...pending];
  pending.clear();
  const values = jobs.map((job) => job.measure());
  jobs.forEach((job, i) => {
    const value = values[i];
    if (value !== null) job.apply(value);
  });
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
  flush();
}
