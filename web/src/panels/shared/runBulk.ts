export interface BulkFailure<T> {
  target: T;
  error: Error;
}

export interface BulkOutcome<T, R> {
  succeeded: { target: T; result: R }[];
  failed: BulkFailure<T>[];
}

// runBulk runs one call per target with bounded concurrency and never stops at
// the first failure, so the caller can report exactly what succeeded.
export async function runBulk<T, R>(
  targets: T[],
  run: (target: T) => Promise<R>,
  concurrency = 4,
): Promise<BulkOutcome<T, R>> {
  const outcome: BulkOutcome<T, R> = { succeeded: [], failed: [] };
  let next = 0;
  async function worker(): Promise<void> {
    while (next < targets.length) {
      const target = targets[next++];
      try {
        outcome.succeeded.push({ target, result: await run(target) });
      } catch (e) {
        outcome.failed.push({
          target,
          error: e instanceof Error ? e : new Error(String(e)),
        });
      }
    }
  }
  const workers = Array.from(
    { length: Math.min(Math.max(1, concurrency), targets.length) },
    worker,
  );
  await Promise.all(workers);
  return outcome;
}
