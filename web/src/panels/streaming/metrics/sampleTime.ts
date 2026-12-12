const SECONDS_THRESHOLD = 1e11;

// A sample is labelled with the time it was taken: the frame's own `ts` (unix
// seconds or milliseconds, or an ISO string) when the server sends one,
// otherwise the time the browser received it. Never the render time, which
// would stamp a replayed history with a single label.
export function sampleTime(ts: unknown, receivedAt?: number): Date {
  if (typeof ts === "number" && Number.isFinite(ts) && ts > 0) {
    return new Date(ts < SECONDS_THRESHOLD ? ts * 1000 : ts);
  }
  if (typeof ts === "string" && ts) {
    const parsed = Date.parse(ts);
    if (!Number.isNaN(parsed)) return new Date(parsed);
  }
  return new Date(receivedAt ?? Date.now());
}

export function sampleTimeLabel(ts: unknown, receivedAt?: number): string {
  return sampleTime(ts, receivedAt).toLocaleTimeString();
}
