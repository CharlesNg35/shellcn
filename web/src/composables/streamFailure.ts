// A refused request (401, 403, 404, 422…) fails the same way on every retry;
// only timeouts, rate limits, server errors and network failures may clear up.
export function isFinalHttpFailure(http: number | undefined): boolean {
  return (
    http !== undefined &&
    http >= 400 &&
    http < 500 &&
    http !== 408 &&
    http !== 429
  );
}

// The server closes a stream that failed for a client-side reason with 4000 +
// the HTTP status (4400 invalid input, 4403 forbidden, 4404 not found).
export function isFinalCloseCode(code: number | undefined): boolean {
  return (
    code !== undefined &&
    code >= 4000 &&
    code < 5000 &&
    isFinalHttpFailure(code - 4000)
  );
}
