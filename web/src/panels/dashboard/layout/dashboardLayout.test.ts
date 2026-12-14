import { describe, expect, it } from "vitest";
import type { DashboardCell } from "@/types/projection";
import {
  MAX_ROWS,
  MIN_ROWS,
  isDefault,
  layoutKey,
  moveKey,
  reconcile,
  resizeItem,
  toStored,
} from "./dashboardLayout";

const cells: DashboardCell[] = [
  { key: "cpu", panel: "metrics", span: 2 },
  { key: "mem", panel: "metrics" },
  { key: "logs", panel: "log_stream" },
];

describe("dashboard layout", () => {
  it("starts from the manifest order and widths", () => {
    expect(reconcile(cells, null)).toEqual([
      { key: "cpu", span: 2 },
      { key: "mem", span: 1 },
      { key: "logs", span: 1 },
    ]);
    expect(isDefault(cells, reconcile(cells, null))).toBe(true);
  });

  it("applies a saved layout, drops gone cells and appends new ones", () => {
    const saved = toStored([
      { key: "logs", span: 2, rows: 6 },
      { key: "gone", span: 1 },
      { key: "cpu", span: 1 },
    ]);
    expect(reconcile(cells, saved)).toEqual([
      { key: "logs", span: 2, rows: 6 },
      { key: "cpu", span: 1 },
      { key: "mem", span: 1 },
    ]);
  });

  it("clamps or ignores malformed saved values", () => {
    expect(reconcile(cells, { v: 1, items: "nope" })).toEqual(
      reconcile(cells, null),
    );
    const out = reconcile(cells, {
      v: 1,
      items: [
        { key: "cpu", span: 9, rows: 999 },
        { key: "mem", span: "x", rows: 1 },
        { key: 42 },
        null,
      ],
    });
    expect(out[0]).toEqual({ key: "cpu", span: 2, rows: MAX_ROWS });
    expect(out[1]).toEqual({ key: "mem", span: 1, rows: MIN_ROWS });
    expect(out).toHaveLength(3);
  });

  it("moves keys with clamping", () => {
    const keys = ["a", "b", "c"];
    expect(moveKey(keys, "a", 2)).toEqual(["b", "c", "a"]);
    expect(moveKey(keys, "c", -5)).toEqual(["c", "a", "b"]);
    expect(moveKey(keys, "b", 1)).toBe(keys);
    expect(moveKey(keys, "z", 0)).toBe(keys);
  });

  it("resizes one cell and can return it to its natural height", () => {
    let layout = reconcile(cells, null);
    layout = resizeItem(layout, "mem", { span: 2, rows: 5 });
    expect(layout[1]).toEqual({ key: "mem", span: 2, rows: 5 });
    layout = resizeItem(layout, "mem", { rows: null });
    expect(layout[1]).toEqual({ key: "mem", span: 2 });
    expect(isDefault(cells, layout)).toBe(false);
  });

  it("names layouts with key-safe parts", () => {
    expect(layoutKey("connection")).toBe("dashboard.connection");
    expect(layoutKey({ kind: "apps/v1 Deployment", firstCell: "pods" })).toBe(
      "dashboard.apps-v1-Deployment.pods",
    );
    expect(layoutKey({})).toBe("dashboard.tab.cells");
    expect(layoutKey({ kind: "x".repeat(100) }).length).toBeLessThanOrEqual(
      128,
    );
  });
});
