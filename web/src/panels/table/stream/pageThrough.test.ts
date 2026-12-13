import { describe, expect, it, vi } from "vitest";
import type { Page, Row } from "@/types/projection";
import { pageThrough, WALK_PAGE_SIZE, type WalkedPage } from "./pageThrough";

const rowsFrom = (start: number, n: number): Row[] =>
  Array.from({ length: n }, (_, i) => ({ id: start + i }));

describe("pageThrough", () => {
  it("hands over each page as it arrives and marks the last", async () => {
    const fetch = vi.fn(
      async (cursor: string, limit: number): Promise<Page<Row>> => {
        expect(limit).toBe(WALK_PAGE_SIZE);
        const at = Number(cursor || 0);
        return {
          items: rowsFrom(at, 2),
          nextCursor: at < 4 ? String(at + 2) : "",
          total: 6,
        };
      },
    );
    const pages: WalkedPage[] = [];
    await pageThrough(
      fetch,
      (p) => pages.push(p),
      new AbortController().signal,
    );
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(["", "2", "4"]);
    expect(pages.map((p) => [p.count, p.last, p.capped])).toEqual([
      [2, false, false],
      [4, false, false],
      [6, true, false],
    ]);
  });

  it("stops at max rows and says rows were left", async () => {
    const fetch = async (cursor: string): Promise<Page<Row>> => ({
      items: rowsFrom(Number(cursor || 0), 3),
      nextCursor: String(Number(cursor || 0) + 3),
    });
    const pages: WalkedPage[] = [];
    await pageThrough(
      fetch,
      (p) => pages.push(p),
      new AbortController().signal,
      5,
    );
    expect(pages.at(-1)).toMatchObject({ count: 5, last: true, capped: true });
    expect(pages.at(-1)!.items).toHaveLength(2);
  });

  it("hands over nothing once aborted", async () => {
    const ctrl = new AbortController();
    const onPage = vi.fn();
    await pageThrough(
      async () => {
        ctrl.abort();
        return { items: rowsFrom(0, 1), nextCursor: "x" };
      },
      onPage,
      ctrl.signal,
    );
    expect(onPage).not.toHaveBeenCalled();
  });
});
