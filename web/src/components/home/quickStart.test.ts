import { describe, expect, it } from "vitest";
import { quickStartPlugins } from "./quickStart";
import type { PluginSummary } from "../../types/projection";

function plugin(name: string, category: string, order: number): PluginSummary {
  return {
    name,
    title: name.toUpperCase(),
    icon: { type: "lucide", value: "server" },
    category: {
      key: category,
      label: category,
      order,
      icon: { type: "lucide", value: "box" },
    },
  };
}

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
