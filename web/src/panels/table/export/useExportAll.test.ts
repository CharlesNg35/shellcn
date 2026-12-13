import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Page, Row } from "@/types/projection";

const addToast = vi.fn();
const exportRecords = vi.fn();
vi.mock("primevue/usetoast", () => ({ useToast: () => ({ add: addToast }) }));
vi.mock("../../shared/exportData", () => ({
  exportRecords: (...args: unknown[]) => exportRecords(...args),
}));

const { useExportAll } = await import("./useExportAll");
const { WALK_PAGE_SIZE } = await import("../stream/pageThrough");

function rowsFrom(start: number, n: number): Row[] {
  return Array.from({ length: n }, (_, i) => ({ id: start + i }));
}

describe("useExportAll", () => {
  beforeEach(() => {
    addToast.mockReset();
    exportRecords.mockReset();
  });

  it("follows cursors until the last page and exports every row", async () => {
    const fetch = vi.fn(
      async (cursor: string, limit: number): Promise<Page<Row>> => {
        expect(limit).toBe(WALK_PAGE_SIZE);
        if (cursor === "") return { items: rowsFrom(0, 2), nextCursor: "c2" };
        return { items: rowsFrom(2, 1), nextCursor: "" };
      },
    );
    const exp = useExportAll({
      name: () => "t",
      columns: () => ["id"],
      fetch,
    });
    await exp.run("csv");
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(["", "c2"]);
    expect(exportRecords).toHaveBeenCalledWith(
      "t",
      ["id"],
      rowsFrom(0, 3),
      "csv",
    );
    expect(addToast.mock.calls[0][0].summary).toBe("Exported 3 rows");
    expect(exp.running.value).toBe(false);
  });

  it("pages by offset when a source reports a total without cursors", async () => {
    const fetch = vi.fn(async (cursor: string): Promise<Page<Row>> => ({
      items: rowsFrom(Number(cursor || 0), cursor ? 1 : 2),
      nextCursor: "",
      total: 3,
    }));
    const exp = useExportAll({ name: () => "t", columns: () => ["id"], fetch });
    await exp.run("json");
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(["", "2"]);
    expect(exportRecords.mock.calls[0][2]).toHaveLength(3);
  });

  it("aborts a cancelled run and never lets it finish a newer one", async () => {
    const signals: AbortSignal[] = [];
    const release: (() => void)[] = [];
    const fetch = vi.fn(
      (cursor: string, _limit: number, signal: AbortSignal) =>
        new Promise<Page<Row>>((resolve) => {
          signals.push(signal);
          release.push(() =>
            resolve({
              items: rowsFrom(0, 1),
              nextCursor: cursor === "" ? "next" : "",
            }),
          );
        }),
    );
    const exp = useExportAll({ name: () => "t", columns: () => ["id"], fetch });
    const first = exp.run("csv");
    exp.cancel();
    expect(signals[0].aborted).toBe(true);
    expect(exp.running.value).toBe(false);

    const second = exp.run("json");
    expect(exp.running.value).toBe(true);
    release[0]();
    await first;
    // The old run stopped: no second page, no export, still running the new one.
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(exp.running.value).toBe(true);
    expect(signals[1].aborted).toBe(false);

    release[1]();
    await Promise.resolve();
    await Promise.resolve();
    release[2]();
    await second;
    expect(fetch.mock.calls.map((c) => c[0])).toEqual(["", "", "next"]);
    expect(exportRecords).toHaveBeenCalledTimes(1);
    expect(exportRecords.mock.calls[0][3]).toBe("json");
    expect(exp.running.value).toBe(false);
  });

  it("reports a failure and exports nothing", async () => {
    const exp = useExportAll({
      name: () => "t",
      columns: () => ["id"],
      fetch: async () => {
        throw new Error("boom");
      },
    });
    await exp.run("csv");
    expect(exportRecords).not.toHaveBeenCalled();
    expect(addToast.mock.calls[0][0]).toMatchObject({
      severity: "error",
      detail: "boom",
    });
  });
});
