import { describe, expect, it } from "vitest";
import { compareCells, sortedOrder } from "./compareCells";
import sharedOrder from "../../../sdk/plugin/testdata/cell_order.json";

describe("compareCells", () => {
  it("orders kinds: empty, bool, number, timestamp, text", () => {
    const values = ["b", "2024-03-04T09:15:00Z", 3, true, null, ""];
    const sorted = [...values].sort(compareCells);
    expect(sorted.slice(0, 2)).toEqual(expect.arrayContaining([null, ""]));
    expect(sorted.slice(2)).toEqual([true, 3, "2024-03-04T09:15:00Z", "b"]);
  });

  it("compares numeric text numerically, not lexically", () => {
    expect(["10", "9", "-2", "1.5"].sort(compareCells)).toEqual([
      "-2",
      "1.5",
      "9",
      "10",
    ]);
  });

  it("tells apart bigints a float rounds together", () => {
    expect(compareCells("9007199254740993", "9007199254740992")).toBe(1);
    expect(compareCells("-9007199254740993", "-9007199254740992")).toBe(-1);
    expect(compareCells("0.10000000000000000001", "0.1")).toBe(1);
    expect(compareCells("1.50", "1.5")).toBe(0);
    expect(compareCells("9007199254740993", "9.007199254740992e15")).toBe(1);
  });

  it("sorts the SDK's shared fixture into the same order as the server", () => {
    const want = sharedOrder as unknown[];
    expect([...want].reverse().sort(compareCells)).toEqual(want);
  });

  it("orders timestamps by instant and text case-insensitively", () => {
    expect(
      compareCells("2024-03-04 10:00:00+02:00", "2024-03-04T09:00:00Z"),
    ).toBe(-1);
    expect(compareCells("apple", "Banana")).toBe(-1);
  });
});

describe("sortedOrder", () => {
  it("sorts by several keys and keeps equal rows stable", () => {
    const rows = [
      ["BR", "3"],
      ["AR", "1"],
      ["BR", "10"],
      ["AR", "1"],
    ];
    expect(
      sortedOrder(rows, [
        { index: 0, desc: false },
        { index: 1, desc: true },
      ]),
    ).toEqual([1, 3, 2, 0]);
    expect(sortedOrder(rows, [])).toEqual([0, 1, 2, 3]);
  });
});
