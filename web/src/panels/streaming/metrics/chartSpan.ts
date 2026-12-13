// Shortest x span a chart shows, so a few seconds of samples still read as a line.
export const MIN_SPAN_MS = 60_000;

export interface ChartSpan {
  from: number;
  collecting: boolean;
}

// While the history is shorter than the chosen range the x axis fits the data
// instead of squeezing it into a sliver at the right edge; once the history
// covers the range the axis becomes the fixed window. Samples `step` apart
// rarely land on the window's start, so a first sample within one step of it
// already covers the range.
export function chartSpan(
  first: number | undefined,
  end: number,
  range: number,
  step = 0,
): ChartSpan {
  const windowStart = end - range;
  if (first === undefined || first - windowStart <= step) {
    return { from: windowStart, collecting: false };
  }
  return {
    from: Math.max(windowStart, Math.min(first, end - MIN_SPAN_MS)),
    collecting: true,
  };
}

// The interval between the oldest samples, where it decides whether the window
// is covered: a backfill can be coarser than the live samples after it. The
// median, so one stalled or bunched sample doesn't skew it.
export function sampleStep(x: readonly number[], oldest = 16): number {
  const gaps: number[] = [];
  for (let i = 1; i < Math.min(x.length, oldest + 1); i += 1) {
    const gap = x[i] - x[i - 1];
    if (gap > 0) gaps.push(gap);
  }
  if (!gaps.length) return 0;
  gaps.sort((a, b) => a - b);
  return gaps[gaps.length >> 1];
}
