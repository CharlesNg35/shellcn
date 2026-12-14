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

  const memory = {
    key: "memUsed",
    unit: "bytes",
    warnAt: 80,
    criticalAt: 95,
    thresholdOf: "memLimit",
  };

  it("scales relative thresholds to the sample field", () => {
    const [group] = chartGroups([memory], (k) =>
      k === "memLimit" ? 1000 : undefined,
    );
    expect(group.lines[0]).toMatchObject({
      warnAt: 800,
      criticalAt: 950,
      limit: { value: 1000, warnPct: 80, criticalPct: 95 },
    });
  });

  it("draws no relative thresholds without a positive base", () => {
    for (const base of [undefined, 0, Number.NaN]) {
      const [group] = chartGroups([memory], () => base);
      expect(group.lines[0].warnAt).toBeUndefined();
      expect(group.lines[0].criticalAt).toBeUndefined();
    }
  });

  it("keeps absolute thresholds as declared", () => {
    const [group] = chartGroups([{ key: "cpu", unit: "%", warnAt: 0 }]);
    expect(group.lines[0].warnAt).toBe(0);
    expect(group.lines[0].limit).toBeUndefined();
  });
});
