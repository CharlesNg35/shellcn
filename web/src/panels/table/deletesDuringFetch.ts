export interface FetchWindow {
  // prune drops rows deleted while the fetch ran, and closes the window.
  prune<T>(
    items: T[],
    uidOf: (item: T) => string | undefined,
  ): { items: T[]; pruned: number };
  close(): void;
}

// A page is listed before its response lands; a delete the watch delivers in
// between would be applied to the old rows and then undone by the stale page,
// leaving a row nothing ever removes. Deletes are final, so replaying them onto
// the page is always safe.
export function createDeleteTracker() {
  const windows = new Set<Set<string>>();
  return {
    record(uid: string | undefined): void {
      if (!uid) return;
      for (const seen of windows) seen.add(uid);
    },
    open(): FetchWindow {
      const seen = new Set<string>();
      windows.add(seen);
      return {
        prune(items, uidOf) {
          windows.delete(seen);
          if (!seen.size) return { items, pruned: 0 };
          const kept = items.filter((r) => !seen.has(uidOf(r) ?? ""));
          return { items: kept, pruned: items.length - kept.length };
        },
        close() {
          windows.delete(seen);
        },
      };
    },
  };
}
