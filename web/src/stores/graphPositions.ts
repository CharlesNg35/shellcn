import { registerSessionCleanup } from "./session";

export const GRAPH_POSITIONS_PREFIX = "shellcn:graph-positions:";

export function graphPositionsKey(
  connectionId: string,
  routeId: string,
  resourceUid: string,
): string {
  return `${GRAPH_POSITIONS_PREFIX}${connectionId}:${routeId}:${resourceUid}`;
}

// Saved layouts name tables and hosts, so they go with the session or the
// connection they belong to.
export function clearGraphPositions(connectionId?: string): void {
  const prefix = connectionId
    ? `${GRAPH_POSITIONS_PREFIX}${connectionId}:`
    : GRAPH_POSITIONS_PREFIX;
  try {
    const doomed: string[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (key?.startsWith(prefix)) doomed.push(key);
    }
    for (const key of doomed) localStorage.removeItem(key);
  } catch {
    // Storage disabled: nothing was saved.
  }
}

registerSessionCleanup("graphPositions", () => clearGraphPositions());
