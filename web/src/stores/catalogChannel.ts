import type { ConnectionFolder, ConnectionSummary } from "../types/projection";

export interface SharedList<T> {
  etag: string;
  body: T[];
}

// What one tab learned from a catalog read: the lists that changed, and
// whether it was a full read (which also carries agent reachability).
export interface CatalogShare {
  // The user the catalog belongs to; a share for anyone else is dropped.
  userId: string;
  connections?: SharedList<ConnectionSummary>;
  folders?: SharedList<ConnectionFolder>;
  full: boolean;
}

const CHANNEL = "shellcn:catalog";

// Tabs of one browser share catalog reads, so a dashboard open in several
// windows costs one request per period and they all show the same health.
export function createCatalogChannel(onShare: (share: CatalogShare) => void) {
  const channel =
    typeof BroadcastChannel === "undefined"
      ? null
      : new BroadcastChannel(CHANNEL);
  let checkedAt = 0;
  let fullAt = 0;

  channel?.addEventListener("message", (e: MessageEvent<CatalogShare>) => {
    const now = Date.now();
    checkedAt = now;
    if (e.data.full) fullAt = now;
    onShare(e.data);
  });

  return {
    publish(share: CatalogShare): void {
      channel?.postMessage(share);
    },
    // True when another tab read the catalog within the last `ms`.
    sharedWithin(ms: number, full = false): boolean {
      return Date.now() - (full ? fullAt : checkedAt) < ms;
    },
  };
}
