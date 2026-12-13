import { describe, expect, it } from "vitest";
import { chartGroups } from "./chartGroups";

describe("chartGroups", () => {
  it("charts declared groups together and the rest by unit", () => {
    const groups = chartGroups([
      { key: "cpu", label: "CPU", unit: "%" },
      { key: "mem", label: "Memory", unit: "%" },
      { key: "rx", label: "In", unit: "bytes/s", group: "Network" },
      { key: "tx", label: "Out", unit: "bytes/s", group: "Network" },
      { key: "rd", label: "Read", unit: "bytes/s" },
      { key: "q", label: "Queries/s" },
    ]);
    expect(groups.map((g) => [g.title, g.lines.map((l) => l.key)])).toEqual([
      ["Usage", ["cpu", "mem"]],
      ["Network", ["rx", "tx"]],
      ["Read", ["rd"]],
      ["Queries/s", ["q"]],
    ]);
    expect(
      new Set(groups.flatMap((g) => g.lines.map((l) => l.color))).size,
    ).toBe(6);
  });
});
