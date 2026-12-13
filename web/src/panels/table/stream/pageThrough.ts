import type { Page, Row } from "@/types/projection";

// Rows per request when walking a whole view: the server's page cap.
export const WALK_PAGE_SIZE = 1000;
// The most rows a walk holds in the browser.
export const WALK_MAX_ROWS = 100_000;

export type PageFetch = (
  cursor: string,
  limit: number,
  signal: AbortSignal,
) => Promise<Page<Row>>;

export interface WalkedPage {
  items: Row[];
  // Rows walked so far, this page included.
  count: number;
  total: number | undefined;
  // True on the last page the walk will read.
  last: boolean;
  // True when the walk stopped at max with rows left.
  capped: boolean;
}

// pageThrough reads every page of a view in order, following the source's
// cursors (or, for a source that reports a total but no cursor, offsets), and
// hands each page over as it arrives, so a caller can show rows while the
// rest load. Stops at max rows or when the signal aborts.
export async function pageThrough(
  fetch: PageFetch,
  onPage: (page: WalkedPage) => void,
  signal: AbortSignal,
  max = WALK_MAX_ROWS,
): Promise<void> {
  let cursor = "";
  let count = 0;
  for (;;) {
    const page = await fetch(cursor, WALK_PAGE_SIZE, signal);
    if (signal.aborted) return;
    const items =
      count + page.items.length > max
        ? page.items.slice(0, max - count)
        : page.items;
    count += items.length;
    const next =
      page.nextCursor ||
      (page.total !== undefined && count < page.total ? String(count) : "");
    const capped = Boolean(next) && count >= max;
    const last = !next || !page.items.length || count >= max;
    onPage({ items, count, total: page.total, last, capped });
    if (last) return;
    cursor = next;
  }
}
