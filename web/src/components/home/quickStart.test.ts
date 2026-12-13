import { describe, expect, it } from "vitest";
import { fullRowCount, quickStartPlugins } from "./quickStart";
import { pluginSummary as plugin } from "@/test/plugins";

describe("quickStartPlugins", () => {
  const catalogue = [
    plugin("redis", "nosql", 3),
    plugin("mysql", "sql", 2),
    plugin("postgresql", "sql", 2),
    plugin("sqlite", "sql", 2),
    plugin("ssh", "shell", 1),
  ];

  it("takes one per category, in category order, before seconds", () => {
    expect(quickStartPlugins(catalogue, 4).map((p) => p.name)).toEqual([
      "ssh",
      "mysql",
      "redis",
      "postgresql",
    ]);
  });

  it("returns the whole catalogue when it is smaller than the limit", () => {
    expect(quickStartPlugins(catalogue, 10)).toHaveLength(5);
    expect(quickStartPlugins([], 4)).toEqual([]);
  });
});

describe("fullRowCount", () => {
  it("fills whole rows of the column count, about the target", () => {
    expect(fullRowCount(20, 4, 8)).toBe(8);
    expect(fullRowCount(20, 3, 8)).toBe(9);
    expect(fullRowCount(20, 5, 8)).toBe(10);
    expect(fullRowCount(20, 2, 8)).toBe(8);
    expect(fullRowCount(20, 1, 8)).toBe(8);
  });

  it("drops a partial last row when the catalogue is short", () => {
    expect(fullRowCount(7, 3, 8)).toBe(6);
    expect(fullRowCount(2, 3, 8)).toBe(2);
    expect(fullRowCount(5, 0, 8)).toBe(5);
  });
});
