// Shortest x span a chart shows, so a few seconds of samples still read as a line.
export const MIN_SPAN_MS = 60_000;

export interface ChartSpan {
  from: number;
  collecting: boolean;
}

// While the history is shorter than the chosen range the x axis fits the data
// instead of squeezing it into a sliver at the right edge; once the history
// covers the range the axis becomes the fixed window.
export function chartSpan(
  first: number | undefined,
  end: number,
  range: number,
): ChartSpan {
  const windowStart = end - range;
  if (first === undefined || first <= windowStart) {
    return { from: windowStart, collecting: false };
  }
  return {
    from: Math.max(windowStart, Math.min(first, end - MIN_SPAN_MS)),
    collecting: true,
  };
}
