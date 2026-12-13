import { describe, expect, it } from "vitest";
import type { DashboardCell } from "@/types/projection";
import {
  DEFAULT_ROWS,
  defaultLayout,
  keyboardMove,
  mergeLayout,
} from "./dashboardLayout";

const cell = (key: string, span?: number): DashboardCell =>
  ({ key, label: key, panel: "metrics", span }) as DashboardCell;

describe("dashboard layout", () => {
  it("packs the manifest's cells by span, two halves to a row", () => {
    expect(
      defaultLayout([cell("host", 2), cell("cpu"), cell("net"), cell("io")]),
    ).toEqual([
      { key: "host", x: 0, y: 0, w: 12, h: DEFAULT_ROWS },
      { key: "cpu", x: 0, y: DEFAULT_ROWS, w: 6, h: DEFAULT_ROWS },
      { key: "net", x: 6, y: DEFAULT_ROWS, w: 6, h: DEFAULT_ROWS },
      { key: "io", x: 0, y: 2 * DEFAULT_ROWS, w: 6, h: DEFAULT_ROWS },
    ]);
  });

  it("keeps saved items, drops invalid or unknown ones and places new cells below", () => {
    const saved = [
      { key: "cpu", x: 0, y: 0, w: 4, h: 10 },
      { key: "gone", x: 4, y: 0, w: 4, h: 10 },
      { key: "net", x: 10, y: 0, w: 6, h: 10 },
      "junk",
    ];
    expect(mergeLayout(saved, [cell("cpu"), cell("net"), cell("io")])).toEqual([
      { key: "cpu", x: 0, y: 0, w: 4, h: 10 },
      { key: "net", x: 0, y: 10, w: 6, h: DEFAULT_ROWS },
      { key: "io", x: 6, y: 10, w: 6, h: DEFAULT_ROWS },
    ]);
  });

  it("falls back to the manifest's layout when nothing saved is usable", () => {
    const cells = [cell("cpu"), cell("net")];
    expect(mergeLayout(null, cells)).toEqual(defaultLayout(cells));
    expect(mergeLayout({ cpu: 1 }, cells)).toEqual(defaultLayout(cells));
  });
});

describe("keyboard moves", () => {
  const items = [
    { key: "host", x: 0, y: 0, w: 12, h: 4 },
    { key: "cpu", x: 0, y: 4, w: 6, h: 20 },
    { key: "net", x: 6, y: 4, w: 6, h: 30 },
  ];

  it("swaps with the neighbour on that side", () => {
    expect(keyboardMove(items, "cpu", 1, 0)).toEqual([
      { key: "cpu", x: 6, y: 4 },
      { key: "net", x: 0, y: 4 },
    ]);
    expect(keyboardMove(items, "net", -1, 0)).toEqual([
      { key: "net", x: 0, y: 4 },
      { key: "cpu", x: 6, y: 4 },
    ]);
  });

  it("goes to the edge when nothing is there, and nowhere past it", () => {
    const lone = [{ key: "cpu", x: 3, y: 0, w: 6, h: 20 }];
    expect(keyboardMove(lone, "cpu", 1, 0)).toEqual([
      { key: "cpu", x: 6, y: 0 },
    ]);
    expect(keyboardMove(lone, "cpu", -1, 0)).toEqual([
      { key: "cpu", x: 0, y: 0 },
    ]);
    expect(keyboardMove(items, "host", 1, 0)).toBeNull();
  });

  it("moves above the card above, or below the card below", () => {
    expect(keyboardMove(items, "cpu", 0, -1)).toEqual([
      { key: "cpu", x: 0, y: 0 },
    ]);
    expect(keyboardMove(items, "host", 0, 1)).toEqual([
      { key: "host", x: 0, y: 34 },
    ]);
    expect(keyboardMove(items, "cpu", 0, 1)).toBeNull();
  });
});
