import { describe, expect, it } from "vitest";
import type { Page, Row } from "@/types/projection";
import { useLoadAll } from "./useLoadAll";

const rowsFrom = (start: number, n: number): Row[] =>
  Array.from({ length: n }, (_, i) => ({ id: start + i }));

function deferredPages() {
  const waiting: ((p: Page<Row>) => void)[] = [];
  const fetch = (): Promise<Page<Row>> =>
    new Promise((resolve) => waiting.push(resolve));
  const settle = async (p: Page<Row>) => {
    waiting.shift()!(p);
    await new Promise((r) => setTimeout(r));
  };
  return { fetch, settle };
}

describe("useLoadAll", () => {
  it("appends pages as they arrive and ends done", async () => {
    const src = deferredPages();
    const all = useLoadAll(src.fetch);
    const seen: [number, boolean][] = [];
    const run = all.stream((items, first) => seen.push([items.length, first]));
    expect(all.phase.value).toBe("loading");
    await src.settle({ items: rowsFrom(0, 2), nextCursor: "2", total: 3 });
    expect(all.loaded.value).toBe(2);
    expect(all.total.value).toBe(3);
    await src.settle({ items: rowsFrom(2, 1), nextCursor: "" });
    await run;
    expect(seen).toEqual([
      [2, true],
      [1, false],
    ]);
    expect(all.phase.value).toBe("done");
  });

  it("stops mid-way and keeps what it has", async () => {
    const src = deferredPages();
    const all = useLoadAll(src.fetch);
    const run = all.stream(() => {});
    await src.settle({ items: rowsFrom(0, 2), nextCursor: "2" });
    all.stop();
    await src.settle({ items: rowsFrom(2, 2), nextCursor: "" });
    await run;
    expect(all.phase.value).toBe("stopped");
    expect(all.loaded.value).toBe(2);
    expect(all.on.value).toBe(true);
    all.exit();
    expect(all.on.value).toBe(false);
  });

  it("rethrows a failure before the first page and reports a later one", async () => {
    const first = useLoadAll(async () => {
      throw new Error("down");
    });
    await expect(first.stream(() => {})).rejects.toThrow("down");

    let calls = 0;
    const later = useLoadAll(async () => {
      if (calls++) throw new Error("gone");
      return { items: rowsFrom(0, 1), nextCursor: "1" };
    });
    await later.stream(() => {});
    expect(later.phase.value).toBe("error");
    expect(later.error.value).toBe("gone");
    expect(later.loaded.value).toBe(1);
  });
});
